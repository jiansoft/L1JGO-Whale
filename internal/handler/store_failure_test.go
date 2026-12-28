package handler

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// brokenDB 是已經關掉的連線池，每次查詢都失敗，不需要真的資料庫。
func brokenDB(t *testing.T) *persist.DB {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), "postgres://127.0.0.1:1/none")
	if err != nil {
		t.Fatal(err)
	}
	pool.Close()
	return &persist.DB{Pool: pool}
}

// 資料庫讀寫失敗時，遊戲裡的狀態照樣處理完，不會卡住或當掉。
func TestStoreFailures(t *testing.T) {
	deps, p, sess := soloDeps(t)
	c := &calls{}
	db := brokenDB(t)
	deps.CharRepo, deps.BuddyRepo, deps.ExcludeRepo = persist.NewCharacterRepo(db), persist.NewBuddyRepo(db), persist.NewExcludeRepo(db)
	deps.HouseRepo, deps.Skill = persist.NewHouseRepo(db), skillSpy{calls: c}

	sendCharacterList(sess, deps)
	if loadCharConfig(p, deps) != nil {
		t.Error("讀不到設定時要用客戶端的預設值")
	}
	loadBuddiesFromDB(p, deps)
	loadExcludesFromDB(p, deps)
	if len(sent(sess)) != 0 || len(p.Buddies) != 0 || len(p.ExcludeList) != 0 {
		t.Error("讀不到資料時不該送出內容")
	}
	if _, ok := taxDeadline(1, deps); ok {
		t.Error("讀不到稅期")
	}

	deps.World.Clans.AddClan(&world.ClanInfo{ClanID: 5, HasHouse: 99, Members: map[int32]*world.ClanMember{}})
	p.ClanID = 5
	deps.Houses = loadYAML(t, data.LoadHouseTable, "houses:\n  - {house_id: 99, keeper_id: 50527, basement_map_id: 3000}\n")
	if !handleHouseHall(sess, p, 50527, deps) || p.MapID != 4 {
		t.Error("查不到有沒有買地下室時不能傳送")
	}

	p.ClassType, p.ElfAttr = 2, 1
	p.AddBuff(&world.ActiveBuff{SkillID: elementalProtectionID, TicksLeft: 50})
	if !handleElfAttrAction(sess, p, 70, "init", deps) || p.ElfAttr != 0 {
		t.Error("屬性沒有去除")
	}
	c.expect(t, "屬性防護一起取消", "移除")

	sent(sess)
	p.PendingYesNoType, p.PendingYesNoData = 512, 7
	HandleAttr(sess, wire(uint16(512), byte(1), "這個小屋的名字真的真的真的真的真的太長太長太長太長太長太長了"), deps)
	if !hasHandlerServerMessage(sent(sess), msgHouseNameTooLong) {
		t.Error("小屋名字太長要提示")
	}
}

func TestRestoreBuffs(t *testing.T) {
	deps, p, _ := soloDeps(t)
	deps.BuffRepo, deps.Skill = persist.NewBuffRepo(brokenDB(t)), skillSpy{calls: &calls{}}
	deps.Polys = loadYAML(t, data.LoadPolymorphTable, "polymorphs:\n  - {poly_id: 29, name: eye, min_level: 1, weapon_equip: 0}\n")
	sword := p.Inv.AddItem(1, 1, "劍", 1, 1, false, 1)
	p.Equip.Set(world.SlotWeapon, sword)
	p.CurrentWeapon, p.HasteItemEquipped = 4, 1
	loadAndRestoreBuffs(p, deps, []persist.BuffRow{
		{SkillID: 43, RemainingTime: 60, SetMoveSpeed: 1},
		{SkillID: 111, RemainingTime: 60, DeltaDodge: 5},
		{SkillID: SkillShapeChange, RemainingTime: 60, PolyID: 29},
	})
	if p.HasBuff(43) || p.MoveSpeed != 0 {
		t.Error("穿著加速裝備就不用恢復加速")
	}
	if b := p.GetBuff(111); b == nil || b.DeltaDodge != 0 {
		t.Errorf("舊紀錄的迴避 = %+v", b)
	}
	if p.PolyID != 29 || p.CurrentWeapon != 0 {
		t.Errorf("變身 %d 還拿著武器 %d", p.PolyID, p.CurrentWeapon)
	}
}

type castleSpy struct {
	CastleManager
	castle *CastleInfo
}

func (s castleSpy) GetCastle(int32) *CastleInfo            { return s.castle }
func (s castleSpy) GetCastleByOwnerClan(int32) *CastleInfo { return s.castle }
func (s castleSpy) IsWarNow(int32) bool                    { return false }

func TestCastleActions(t *testing.T) {
	deps, p, sess := soloDeps(t)
	p.ClanID = 5
	deps.Castle = castleSpy{castle: &CastleInfo{CastleID: 1, Name: "KENT", PublicMoney: 3_000_000_000}}
	handleCastleInex(sess, p, deps)
	if !anyContains(sent(sess), packet.S_OPCODE_MESSAGE_CODE, []byte("2000000000")) {
		t.Error("客戶端最多顯示二十億")
	}
	deps.Castles = loadYAML(t, data.LoadCastleTable, "castles:\n  - {id: 1, war_area: {x1: 100, x2: 200, y1: 100, y2: 200, map: 4}}\n")
	broken, far := &world.DoorInfo{ID: 70, X: 150, Y: 150, MapID: 4, HP: 1, MaxHP: 100}, &world.DoorInfo{ID: 71, X: 900, Y: 900, MapID: 4, HP: 1, MaxHP: 100}
	deps.World.AddDoor(broken)
	deps.World.AddDoor(far)
	handleCastleGateRepair(sess, p, deps)
	if broken.HP != 100 || far.HP != 1 {
		t.Errorf("城門 %d、外面的門 %d", broken.HP, far.HP)
	}
	sent(sess)
	deps.Castle = castleSpy{}
	for npc := range guardCastleMap {
		handleAskWarTime(sess, &world.NpcInfo{ID: 70, NpcID: npc}, deps)
	}
	if len(sent(sess)) != 0 {
		t.Error("沒有這座城就沒有攻城時間")
	}
}

type breakSpy struct{ GMCommandManager }

func (breakSpy) BreakWeapon(*world.PlayerInfo, int8) (string, bool) { return "SWORD", true }

func TestNpcAndCommandLeftovers(t *testing.T) {
	deps, p, sess := soloDeps(t)
	c := &calls{}
	deps.NpcServices, _ = data.LoadNpcServiceTable("../../data/yaml/npc_services.yaml")
	deps.Skill, deps.NpcSvc, deps.GMCmd = skillSpy{calls: c}, npcSvcSpy{calls: c}, breakSpy{}
	cancel := deps.NpcServices.Cancel()
	npc := &world.NpcInfo{ID: 70, NpcID: cancel.NpcID, MapID: 4, X: 33000, Y: 33000}
	deps.World.AddNpc(npc)
	handleNpcActionZero(sess, p, npc, 70, deps)
	c.expect(t, "等級太高")
	p.Level = cancel.MaxLevel
	handleNpcActionZero(sess, p, npc, 70, deps)
	c.expect(t, "新手", "消除")

	gmBroken(sess, p, []string{"30"}, deps)
	if !anyContains(sent(sess), packet.S_OPCODE_SAY, []byte("SWORD")) && len(c.got) != 0 {
		t.Error("沒有回報損壞的武器")
	}
	npc.NpcID, deps.Race = 70041, raceSpy{}
	HandleNpcTalk(sess, wire(int32(70)), deps)
	if !anyContains(sent(sess), packet.S_OPCODE_HYPERTEXT, []byte("maeno1")) {
		t.Error("賽跑管理員沒有對話")
	}
	// 小屋主人點管家，管家沒有對話頁
	deps.World.Clans.AddClan(&world.ClanInfo{ClanID: 5, HasHouse: 99, Members: map[int32]*world.ClanMember{}})
	p.ClanID, deps.Houses = 5, houseTable(t, 99, 50527)
	deps.NpcActions = loadYAML(t, data.LoadNpcActionTable, "actions: []\n")
	handleHousekeeperTalk(sess, p, 70, 50527, deps)
	if len(sent(sess)) != 0 {
		t.Error("沒有對話頁就不送")
	}
}
