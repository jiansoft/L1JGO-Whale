package handler

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/data/datatest"
	"github.com/l1jgo/server/internal/dialog"
	gonet "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

func TestShowPlayerExtras(t *testing.T) {
	deps, viewer, sess := soloDeps(t)
	other := joinWorld(t, deps, 2, "乙")
	other.PrivateShop, other.ShopChat = true, []byte("SALE")
	ShowPlayer(viewer, other, deps.World)
	if !anyContains(sent(sess), packet.S_OPCODE_ACTION, []byte("SALE")) {
		t.Error("看不到擺攤招牌")
	}
	other.PrivateShop, other.Fishing, other.MapID = false, true, 5300
	ShowPlayer(viewer, other, deps.World)
	if !hasHandlerActionGfxPacket(sent(sess), other.CharID, fishingAction) {
		t.Error("看不到釣魚的樣子")
	}
}

func TestBroadcastCrown(t *testing.T) {
	deps, lord, sess := soloDeps(t)
	clan := &world.ClanInfo{ClanID: 5, LeaderID: 1}
	BroadcastCrown(clan, 3, deps.World)
	if countOpcode(sent(sess), packet.S_OPCODE_CASTLEMASTER) != 1 {
		t.Error("盟主自己要看到皇冠")
	}
	lord.ClassType = 1
	BroadcastCrown(clan, 3, deps.World)
	BroadcastCrown(&world.ClanInfo{LeaderID: 77}, 3, deps.World)
	if len(sent(sess)) != 0 {
		t.Error("盟主不在線上或不是王族時沒有皇冠")
	}
}

func TestResurrectionLimits(t *testing.T) {
	deps, p, _ := soloDeps(t)
	joinWorld(t, deps, 2, "祭司")
	revive := func(maxHP, maxMP int32) {
		p.Dead, p.MaxHP, p.MaxMP, p.MP = true, maxHP, maxMP, 99
		p.PendingResSkill, p.PendingResCaster, p.PendingResGres = 9999, 2, true
		p.ExpRes, p.GresValid = 1, true
		handleResurrectionResponse(p.Session, p, true, deps)
	}
	p.Level = 0
	if revive(100, 5); p.HP != 1 || p.MP != 5 {
		t.Errorf("HP=%d MP=%d，至少要有 1 點血，魔力不能超過上限", p.HP, p.MP)
	}
	if p.ExpRes != 0 {
		t.Error("終極返生術要找回經驗")
	}
	p.Level = 50
	if revive(10, 5); p.HP != 10 {
		t.Errorf("HP=%d，不能超過上限 10", p.HP)
	}
}

func TestTeleportScrollDestination(t *testing.T) {
	deps, p, sess := soloDeps(t)
	clan := &world.ClanInfo{ClanID: 5, LeaderID: 9, WarehouseUsingCharID: 1, Members: map[int32]*world.ClanMember{}}
	deps.World.Clans.AddClan(clan)
	p.ClanID = 5
	deps.World.AddDoor(&world.DoorInfo{ID: 70, X: 33441, Y: 32801, MapID: 4, OpenStatus: world.DoorActionClose})
	for i, dead := range []bool{false, true} {
		deps.World.AddPet(&world.PetInfo{ID: int32(800 + i), OwnerCharID: 1, MapID: 4, X: p.X, Y: p.Y, Dead: dead})
		deps.World.AddSummon(&world.SummonInfo{ID: int32(810 + i), OwnerCharID: 1, MapID: 4, X: p.X, Y: p.Y, Dead: dead})
	}
	p.HasTeleport, p.TeleportX, p.TeleportY, p.TeleportMapID = true, 33440, 32800, 4
	HandleTeleport(sess, wire(), deps)
	if p.X != 33440 || p.HasTeleport || clan.WarehouseUsingCharID != 0 {
		t.Errorf("沒有傳送、或沒有放開血盟倉庫：X=%d 使用者=%d", p.X, clan.WarehouseUsingCharID)
	}
	if alive, body := deps.World.GetPet(800), deps.World.GetPet(801); abs32(alive.X-p.X) > 1 || body.X == alive.X {
		t.Error("活的寵物跟著走，屍體留在原地")
	}
	if alive, body := deps.World.GetSummon(810), deps.World.GetSummon(811); abs32(alive.X-p.X) > 1 || body.X == alive.X {
		t.Error("活的召喚獸跟著走，屍體留在原地")
	}
	if _, ok := p.Known.Doors[70]; !ok {
		t.Error("看不到附近的門")
	}
}

func abs32(v int32) int32 { return max(v, -v) }

// 不能帶寵物的地圖，寵物留在原地等。
func TestTeleportWithoutPets(t *testing.T) {
	deps, p, sess := soloDeps(t)
	deps.MapData = blockedMap(t, 88)
	deps.World.AddPet(&world.PetInfo{ID: 800, OwnerCharID: 1, MapID: 4, X: p.X, Y: p.Y})
	TeleportPlayer(sess, p, 33000, 33000, 88, 0, deps)
	if deps.World.GetPet(800).MapID != 4 {
		t.Error("寵物跟進了不能帶寵物的地圖")
	}
}

// blockedMap 是只有一格、而且不能走、不能帶寵物的地圖。
func blockedMap(t *testing.T, id int16) *data.MapDataTable {
	t.Helper()
	return newHandlerSkillMapData(t, id, true)
}

func TestSpotsOnBlockedMap(t *testing.T) {
	deps, p, sess := soloDeps(t)
	deps.MapData = blockedMap(t, 4)
	for range 50 {
		if x, y := randomSpotNear(p, deps); x != p.X || y != p.Y {
			t.Fatalf("站到不能走的 %d,%d", x, y)
		}
	}
	var err error
	if deps.Npcs, err = datatest.Npcs(); err != nil {
		t.Fatal(err)
	}
	gmStressTest(sess, p, []string{"45005", "3", "2"}, deps)
	if n := len(deps.World.NpcList()); n != 0 {
		t.Errorf("不能走的地圖上生了 %d 隻", n)
	}
}

func TestPortalPacket(t *testing.T) {
	deps, p, sess := soloDeps(t)
	deps.Portals = loadYAML(t, data.LoadPortalTable,
		"- {src_x: 100, src_y: 100, src_map_id: 4, dst_x: 200, dst_y: 200, dst_map_id: 4}\n"+
			"- {src_x: 32540, src_y: 32728, src_map_id: 4, dst_x: 5, dst_y: 5, dst_map_id: 6}\n")
	for name, tt := range map[string]struct {
		x, y       int32 // 玩家
		srcX, srcY uint16
		wantX      int32
	}{
		"沒有傳送門": {100, 100, 101, 100, 100}, "左上方": {99, 98, 100, 100, 200}, "太遠": {100, 104, 100, 100, 100},
		"沒有船票": {32540, 32728, 32540, 32728, 32540},
	} {
		p.X, p.Y, p.MapID = tt.x, tt.y, 4
		HandleEnterPortal(sess, wire(tt.srcX, tt.srcY), deps)
		if p.X != tt.wantX {
			t.Errorf("%s：X=%d，應該是 %d", name, p.X, tt.wantX)
		}
	}
	// 走進碼頭也一樣：沒有船票就當一般走路
	p.X, p.Y, p.Heading = 32540, 32729, 0
	HandleMove(sess, moveReader(32540, 32729, 0), deps)
	if p.MapID != 4 || p.Y != 32728 {
		t.Errorf("沒有船票走到碼頭：地圖 %d Y %d", p.MapID, p.Y)
	}
}

func TestMoveOntoTrapAndRejectShowsDoors(t *testing.T) {
	deps, p, sess := soloDeps(t)
	c := &calls{}
	deps.Trap = trapSpy{calls: c}
	dir := t.TempDir()
	writeHandlerTestYAML(t, dir, "traps.yaml", "- {trap_id: 1, type: 1}\n")
	writeHandlerTestYAML(t, dir, "spawnlist_trap.yaml", "- {trap_id: 1, map_id: 4, x: 33001, y: 32999, count: 1}\n")
	traps, err := data.LoadTrapData(dir)
	if err != nil {
		t.Fatal(err)
	}
	deps.TrapMgr = world.NewTrapManager(traps, nil)
	if deps.TrapMgr.Count() != 1 {
		t.Fatal("陷阱沒有讀到")
	}
	HandleMove(sess, moveReader(uint16(p.X), uint16(p.Y), 0), deps)
	c.expect(t, "踩到陷阱", "陷阱")
	deps.World.AddDoor(&world.DoorInfo{ID: 70, X: p.X + 1, Y: p.Y, MapID: 4})
	rejectMove(sess, p, deps.World, deps)
	if _, ok := p.Known.Doors[70]; !ok {
		t.Error("退回原位後看不到門")
	}
}

func TestOpenDoorRules(t *testing.T) {
	deps, p, sess := soloDeps(t)
	p.ClanID, deps.Houses = 5, houseTable(t, 1, 2)
	door := &world.DoorInfo{ID: 70, DoorID: 1, X: 33000, Y: 33000, MapID: 4, KeeperID: 999, OpenStatus: world.DoorActionClose}
	deps.World.AddDoor(door)
	HandleOpen(sess, wire(uint16(0), uint16(0), int32(70)), deps)
	if door.OpenStatus != world.DoorActionClose {
		t.Error("不知道是誰家的門不能開")
	}
	key := p.Inv.AddItem(40163, 2, "黃金鑰匙", 1, 1, true, 1)
	door.KeeperID, door.DoorID = 0, 6006
	HandleOpen(sess, wire(uint16(0), uint16(0), int32(70)), deps)
	if door.OpenStatus != world.DoorActionOpen || key.Count != 1 {
		t.Errorf("一把鑰匙開一次門：狀態 %d 剩 %d 把", door.OpenStatus, key.Count)
	}
}

func TestDialogEngine(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"900_a/_routes.yaml": "on_talk:\n  - {when: {level_lt: 10}, send: page, refresh: 1s}\non_action:\n  go: {then_send: page}\n",
		"900_a/page.htm":     "HELLO", "900_a/bad.htm": "{{.NoSuchField}}",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	regs, err := dialog.LoadAll(dir)
	if err != nil {
		t.Fatal(err)
	}
	deps, p, sess := soloDeps(t)
	deps.Dialogs = dialog.NewManager()
	deps.Dialogs.SetAll(regs)
	deps.World.AddNpc(&world.NpcInfo{ID: 70, NpcID: 900, MapID: 4, X: 33000, Y: 33000})
	if TryDispatchTalk(sess, p, 70, deps) {
		t.Error("50 級沒有適合的對話")
	}
	p.Level = 5
	if !TryDispatchTalk(sess, p, 70, deps) || p.LiveDialog == nil || p.LiveDialog.ExpiresAt <= p.LiveDialog.NextRefreshAt {
		t.Fatalf("沒有掛上會自動更新的對話：%+v", p.LiveDialog)
	}
	SetDialogManagerForLive(deps)
	render := liveDialogRenderers[yamlDialogRenderKey]
	if got := render(p); !bytes.Contains([]byte(got), []byte("HELLO")) {
		t.Errorf("更新內容 = %q", got)
	}
	p.LiveDialog.YamlNpcID = 1
	if got := render(p); got != "" {
		t.Errorf("沒有這個 NPC 的對話，卻得到 %q", got)
	}
	HandleWindows(sess, wire(byte(13)), deps)
	if p.LiveDialog != nil {
		t.Error("關閉視窗要停止更新")
	}
	sent(sess)
	if !TryDispatchAction(sess, p, 70, "go", deps) || len(sent(sess)) == 0 {
		t.Error("按鈕沒有送出下一頁")
	}
	for _, key := range []string{"沒有這頁", "bad"} {
		sendDialogByKey(sess, p, 70, regs[900], key, 0, 0, deps)
	}
	if len(sent(sess)) != 0 {
		t.Error("壞掉的頁面不能送出")
	}
}

type giveSpy struct {
	ItemCreateManager
	*calls
}

func (s giveSpy) GiveItem(_ *gonet.Session, _ *world.PlayerInfo, id, _ int32) (*world.InvItem, bool) {
	s.add("給 " + Itoa(id))
	return nil, true
}

func TestDialogEffectAdapter(t *testing.T) {
	deps, p, sess := soloDeps(t)
	c := &calls{}
	deps.ItemCreate = giveSpy{calls: c}
	a := newDialogEffectAdapter(deps)
	if !a.GiveItem(sess, p, 5, 1) {
		t.Error("沒有給道具")
	}
	c.expect(t, "給道具", "給 5")
	if a.Teleport(p, 4, 100, 200, 2); p.X != 100 || p.Y != 200 {
		t.Errorf("傳送到 %d,%d", p.X, p.Y)
	}
	deps.Dialogs = dialog.NewManager()
	deps.QuestWorld = struct{ QuestWorldManager }{}
	if wireDialogDungeonLookup(deps); deps.Dialogs.DungeonIDOf != nil {
		t.Error("查不到副本的系統不用接")
	}
	deps.QuestWorld = dungeonSpy{calls: c, inst: &world.QuestInstance{ID: 8, QuestID: 148}}
	wireDialogDungeonLookup(deps)
	if in, out := deps.Dialogs.DungeonIDOf(8), deps.Dialogs.DungeonIDOf(9); in != 148 || out != 0 {
		t.Errorf("副本 = %d、%d", in, out)
	}
}

func TestCookingBroadcastAndRefusal(t *testing.T) {
	deps, p, sess := soloDeps(t)
	c := &calls{}
	viewer := joinWorld(t, deps, 2, "乙")
	p.Str, p.Con = 50, 50
	deps.World.AddGroundEffect(&world.GroundEffect{ID: 70, GfxID: campfireGfxID, X: p.X, Y: p.Y, MapID: 4})
	cook := func() {
		for _, id := range cookingRecipes[0].Materials {
			if p.Inv.FindByItemID(id) == nil {
				p.Inv.AddItem(id, 1, "材料", 1, 1, true, 1)
			}
		}
		p.ActiveBuffs = nil
		makeCooking(sess, p, 0, deps)
	}
	cook()
	deps.NpcSvc, deps.ItemCreate = npcSvcSpy{calls: c, refuse: true}, giveSpy{calls: c}
	cook()
	c.expect(t, "消耗失敗就停", "消耗")
	deps.NpcSvc = npcSvcSpy{calls: c}
	cook()
	if !hasHandlerOpcode(sent(viewer.Session), packet.S_OPCODE_EFFECT) {
		t.Error("旁邊的人看不到料理特效")
	}
}

func TestSmallRules(t *testing.T) {
	p := &world.PlayerInfo{MR: 30, BaseMR: 10, Level: 40, InCharReset: true, ResetOriginal: world.ResetOriginal{Level: 55, HP: 77}}
	if TotalMR(p) != 40 {
		t.Error(TotalMR(p))
	}
	p.AddBuff(&world.ActiveBuff{SkillID: skillEraseMagic, TicksLeft: 50})
	if TotalMR(p) != 10 {
		t.Errorf("中了魔法消除剩 %d，應該是四分之一", TotalMR(p))
	}
	if row := CharacterSaveRow(p); row.Level != 55 || row.HP != 77 {
		t.Errorf("重置到一半存成 %d 級 %d 血", row.Level, row.HP)
	}
	p.AddBuff(&world.ActiveBuff{SkillID: 1, TicksLeft: 500, SetInvisible: true})
	p.AddBuff(&world.ActiveBuff{SkillID: 2, TicksLeft: 1})
	if rows := BuffRowsFromPlayer(p); len(rows) != 1 || rows[0].SkillID != skillEraseMagic {
		t.Errorf("隱身與快結束的效果不用存：%+v", rows)
	}
	for item, want := range map[int32]bool{HorseHelmet: true, 40006: true} {
		if charge := FreshCharge(&data.ItemInfo{ItemID: item, MaxChargeCount: 10}); want && charge <= 0 {
			t.Errorf("%d 新的只能用 %d 次", item, charge)
		}
	}
	if FreshCharge(&data.ItemInfo{ItemID: HorseHelmet}) != 50 {
		t.Error("騎馬頭盔可以用 50 次")
	}
}

func TestUseItemGuards(t *testing.T) {
	deps, p, sess := soloDeps(t)
	ghost := p.Inv.AddItem(999999, 1, "不存在", 1, 1, false, 1)
	HandleUseItem(sess, useItemReader(ghost.ObjectID), deps)
	potion := p.Inv.AddItem(40010, 1, "藥水", 1, 1, false, 1)
	info := deps.Items.Get(40010)
	setItemDelay(p, info.DelayID, 60_000)
	deps.ItemUse = boxSpy{calls: &calls{}} // 冷卻中不會叫到 UseConsumable
	HandleUseItem(sess, useItemReader(potion.ObjectID), deps)
	if info.DelayID == 0 || len(sent(sess)) != 0 || potion.Count != 1 {
		t.Error("冷卻中的藥水不能用")
	}
}

func TestSlipperyLeftovers(t *testing.T) {
	deps, p, sess := soloDeps(t)
	// 沒有接離開世界的流程時，至少把人移出世界
	HandleChangeChar(sess, wire(), deps)
	if deps.World.GetByCharID(1) != nil {
		t.Error("切換角色後人還在世界裡")
	}
	deps.World.AddPlayer(p)
	// 一般聊天裡的 GM 指令不會被別人看到
	p.AccessLevel = gmAccessLevel
	other := joinWorld(t, deps, 2, "乙")
	HandleChat(sess, chatShowIDReader(ChatNormal, ".help"), deps)
	if len(sent(other.Session)) != 0 {
		t.Error("旁邊的人看到 GM 指令")
	}
	npc := &world.NpcInfo{ID: 70, NpcID: 900, Dead: true, MapID: 4, X: p.X, Y: p.Y}
	deps.World.AddNpc(npc)
	gmKill(sess, p, nil, deps)
	gmKillAll(sess, p, deps)
	if npc.DeleteTimer != 0 {
		t.Error("已經死的不能再殺一次")
	}
	if sameAlliance(p, other, deps) {
		t.Error("沒有血盟就沒有同盟")
	}
	// 家具的模板不見了、NPC 已經不在世界裡
	var err error
	if deps.Npcs, err = datatest.Npcs(); err != nil {
		t.Fatal(err)
	}
	spawnFurnitureNpc(p, 5, -1, deps)
	deps.World.AddFurnitureNpc(5, 12345)
	removeFurnitureNpc(12345, 5, deps)
	if deps.World.GetFurnitureNpc(5) != 0 {
		t.Error("家具紀錄沒有清掉")
	}
	if _, _, _, _, msg := parseGMItemArgs([]string{"5", "+7"}); msg != "" {
		t.Errorf("一般寫法被拒絕：%s", msg)
	}
	if _, _, _, _, msg := parseGMItemArgs(nil); msg == "" {
		t.Error("沒有參數要說明")
	}
	if canApproveJoin(p, deps) {
		t.Error("沒有血盟的人不能收人")
	}
}

// 記憶體中的登錄（沒有接資料庫）也能用；沒申請過的取消算成功。
func TestClanMatchingWithoutDatabase(t *testing.T) {
	deps, p, sess := soloDeps(t)
	m := NewClanMatchingManager(nil, deps.Log)
	deps.ClanMatching = m
	for i, name := range []string{"甲盟", "乙盟"} {
		deps.World.Clans.AddClan(&world.ClanInfo{ClanID: int32(5 + i), ClanName: name, LeaderID: 99, Members: map[int32]*world.ClanMember{}})
		if !m.AddListing(&persist.ClanListing{ClanName: name}) {
			t.Fatal("登錄失敗")
		}
	}
	if !m.RemoveApply(5, 1) {
		t.Error("沒申請過，取消算成功")
	}
	handleClanMatchingBrowse(sess, p, deps)
	if out := sent(sess); len(out) != 1 || out[0][3] != 2 {
		t.Errorf("目錄 = %v", out)
	}
}

func TestAllianceNames(t *testing.T) {
	deps, p, sess := soloDeps(t)
	deps.Alliances = NewAllianceManager()
	for i, name := range []string{"ONE", "TWO", "THREE"} {
		deps.World.Clans.AddClan(&world.ClanInfo{ClanID: int32(5 + i), ClanName: name, Members: map[int32]*world.ClanMember{}})
	}
	p.ClanID = 5
	deps.Alliances.AddAlliance(&AllianceInfo{OrderID: 1, ClanIDs: [4]int32{5, 6, 7}})
	handleAllianceQuery(sess, p, deps)
	if !slices.ContainsFunc(sent(sess), func(b []byte) bool { return bytes.Contains(b, []byte("TWO THREE")) }) {
		t.Error("沒有列出全部的同盟")
	}
}
