package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// 角色重置：點數比初始還少的人以目前等級為目標；升滿就不能再加點；用過萬能藥的人要先分配完才結束。
func TestCharResetLimits(t *testing.T) {
	s, deps, p, _ := newResetFlow(t)
	p.Level, p.BonusStats, p.ElixirStats = 20, 0, 30
	s.Start(p.Session, p)
	if p.ResetMaxLevel != 20 {
		t.Fatalf("目標等級應是目前的 20 級：%d", p.ResetMaxLevel)
	}
	p.ResetTempLevel = 20
	before := p.ResetStats
	for stat := range byte(6) {
		s.ResetStage2(p.Session, p, stat+1)
	}
	if p.ResetStats != before {
		t.Fatalf("已經升滿，加的點要退回：%+v，應為 %+v", p.ResetStats, before)
	}
	drainSkillTestPackets(p.Session)
	s.ResetStage2(p.Session, p, 0x08)
	if !p.InCharReset {
		t.Fatal("萬能藥點數還沒分配，不能結束")
	}
	give(t, deps, p, 49142, 1)
	p.ResetElixirStats = 0
	s.ResetStage2(p.Session, p, 0x08)
	if p.InCharReset || total(p, 49142) != 1 {
		t.Fatalf("結束時只用掉一根蠟燭：%d", total(p, 49142))
	}
}

// 旅館：身上的錢剛好付完時金幣要消失；背包放不下鑰匙就不收錢；租房與退房都寫進資料庫。
func TestInnRoomIsSaved(t *testing.T) {
	s, deps := newInnFlow(t)
	deps.InnRepo = persist.NewInnRepo(newFlowDB(t))
	if err := deps.InnRepo.EnsureRooms(t.Context(), flowInnNpc); err != nil {
		t.Fatal(err)
	}
	keeper := &world.NpcInfo{ID: 900, NpcID: flowInnNpc, Name: "旅館老闆", X: 33000, Y: 33000, MapID: 4}
	deps.World.AddNpc(keeper)
	lodger := func() int32 {
		t.Helper()
		rooms, err := deps.InnRepo.LoadAll(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rooms {
			if r.NpcID == flowInnNpc && r.RoomNumber == 0 {
				return r.LodgerID
			}
		}
		t.Fatal("資料庫沒有這間房")
		return 0
	}
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	s.RentRoom(sess, p, keeper.ID, flowInnNpc, 1) // 沒錢
	give(t, deps, p, world.AdenaItemID, innPricePerKey)
	deps.ItemCreate = refuseItems{}
	s.RentRoom(sess, p, keeper.ID, flowInnNpc, 1)
	if total(p, world.AdenaItemID) != innPricePerKey || lodger() != 0 {
		t.Fatal("放不下鑰匙就不能收錢")
	}
	deps.ItemCreate = NewItemCreateSystem(deps)
	s.RentRoom(sess, p, keeper.ID, flowInnNpc, 1)
	drainSkillTestPackets(sess)
	if lodger() != p.CharID {
		t.Fatal("租房要寫進資料庫")
	}
	if p.Inv.FindByItemID(world.AdenaItemID) != nil {
		t.Fatal("錢花光了，背包不能留著 0 個金幣")
	}
	s.ReturnRoom(sess, p, keeper.ID, flowInnNpc)
	if lodger() != 0 {
		t.Fatal("退房要寫進資料庫")
	}
}

// 鬼屋：開始與結束時開關所有的門；中途離線或已經離開的人不影響收場。
func TestHauntedHouseDoorsAndLeavers(t *testing.T) {
	w := newFullWorld(t)
	s := NewHauntedHouseSystem(w.deps.World, w.deps)
	s.Update(0)
	stay, gone, left := w.player(t, 1, "甲"), w.player(t, 2, "乙"), w.player(t, 3, "丙")
	for _, p := range []*world.PlayerInfo{stay, gone, left} {
		s.AddMember(p.Session, p)
	}
	door := &world.DoorInfo{ID: world.NextDoorID(), DoorID: 1, X: 32722, Y: 32831, MapID: 5140, OpenStatus: world.DoorActionClose}
	w.deps.World.AddDoor(door)
	w.deps.World.RemovePlayer(gone.SessionID)
	s.startGame()
	if door.OpenStatus != world.DoorActionOpen {
		t.Fatal("開始時門要打開")
	}
	left.MapID = 4
	s.endGame()
	if door.OpenStatus != world.DoorActionClose || stay.MapID != 4 || len(s.members) != 0 {
		t.Fatal("結束時門要關上、人要送出去")
	}
	w.drain()
	w.deps.ItemCreate = refuseItems{}
	s.GiveReward(stay.Session, stay)
	if stay.Inv.Size() != 0 || len(drainSkillTestPackets(stay.Session)) != 0 {
		t.Fatal("放不下獎品就沒有獎品")
	}
}

// 魔法卷軸：30 級的空白卷軸最多寫到第 32 個魔法；卷軸也能對準寵物；背包放不下時沒有成品。
func TestMagicScrollCases(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	use := w.deps.ItemUse.(*ItemUseSystem)
	if n, ok := blankMagicScrollMaxIndex(40093); !ok || n != 31 {
		t.Fatalf("40093 最多到 %d", n)
	}
	pet := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, X: p.X + 2, Y: p.Y, MapID: p.MapID, HP: 10, MaxHP: 10}
	w.deps.World.AddPet(pet)
	if !use.magicScrollTargetInRange(p, &data.SkillInfo{Ranged: 3}, pet.ID) {
		t.Fatal("寵物在範圍內")
	}
	info := w.deps.Items.Get(40859)
	create := w.deps.ItemCreate
	w.deps.ItemCreate = refuseItems{}
	if use.addItemWithPacket(p.Session, p, info, 1) != nil {
		t.Fatal("放不下就沒有成品")
	}
	w.deps.ItemCreate = nil
	use.addItemWithPacket(p.Session, p, info, 1)
	use.addItemWithPacket(p.Session, p, info, 1)
	w.deps.ItemCreate = create
	if total(p, 40859) != 2 {
		t.Fatalf("卷軸應疊在一起：%d", total(p, 40859))
	}
}

// 會飛和會鑽地的怪出生時的樣子；1245 號外型的怪現身時動作不同。
func TestInitialHiddenMonsters(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for _, tt := range []struct {
		npcID  int32
		hidden int
	}{{45067, world.NpcHiddenFly}, {97259, world.NpcHiddenSink}} {
		n := &world.NpcInfo{NpcID: tt.npcID}
		applyNpcInitialHideRoll(n, 0)
		if n.HiddenStatus != tt.hidden {
			t.Errorf("%d：%d，應為 %d", tt.npcID, n.HiddenStatus, tt.hidden)
		}
	}
	n := w.npc(t, 45008, p.X+1, p.Y)
	n.GfxID, n.HiddenStatus = 1245, world.NpcHiddenSink
	w.drain()
	if !npcAppearOnGroundLikeJava(n, w.deps.World, p) || n.HiddenStatus != 0 {
		t.Fatal("應該現身")
	}
}

// 升級道具與分解：材料有剩就只扣用掉的數量。
func TestNpcServiceKeepsLeftovers(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	svc := w.deps.NpcSvc.(*NpcServiceSystem)
	give(t, w.deps, p, 40044, 5)
	give(t, w.deps, p, 40045, 5)
	svc.NpcUpgrade(p.Session, p, &data.ItemUpgrade{
		MainItemID: 40044, MainItemCount: 2, NeedItemIDs: []int32{40045}, NeedCounts: []int32{3}, UpgradeChance: 100, NewItemID: 40318,
	})
	if total(p, 40044) != 3 || total(p, 40045) != 2 || total(p, 40318) != 1 {
		t.Fatalf("剩 %d、%d", total(p, 40044), total(p, 40045))
	}
	w.drain()
	gem := p.Inv.FindByItemID(40044)
	if !svc.Refine(p.Session, p, []handler.RefineInput{{ObjectID: gem.ObjectID, Count: 1}}, 40318, 1) || total(p, 40044) != 2 {
		t.Fatalf("分解一個後剩 %d", total(p, 40044))
	}
}

// 隊伍：加入時有隊員已經離線也照常通知其他人；距離取兩個方向比較遠的那個。
func TestPartyWithOfflineMember(t *testing.T) {
	f := newPartyFlow(t, 3)
	f.join(0, 1)
	f.deps.World.RemovePlayer(f.sess[1].ID)
	f.join(0, 2)
	if f.members(0) != 3 {
		t.Fatalf("應有 3 人：%d", f.members(0))
	}
	f.p[2].X, f.p[2].Y = 33001, 33009
	if isInRange(f.p[0], f.p[2], 8) || !isInRange(f.p[0], f.p[2], 9) {
		t.Fatal("距離是 9 格")
	}
}

// 寵物比賽：先報名的人離線後，剩下的人補上新的對手；第二隻寵物贏時獎牌給第二位；背包放不下就沒有獎牌。
func TestPetMatchSecondPlayerWins(t *testing.T) {
	f := newPetFlow(t)
	ws := f.deps.World
	match := NewPetMatchSystem(f.deps)
	rival := f.player(t, 2, "對手")
	enter := func(p *world.PlayerInfo) {
		t.Helper()
		collar := give(t, f.deps, p, petCollarNormal, 1)
		if err := f.deps.PetRepo.Save(t.Context(), &persist.PetRow{ItemObjID: collar.ObjectID, NpcID: highWolf, Name: p.Name, Level: 30, HP: 300, MaxHP: 300}); err != nil {
			t.Fatal(err)
		}
		if !match.EnterPetMatch(p.Session, p, collar.ObjectID) {
			t.Fatalf("%s 報名失敗", p.Name)
		}
	}
	medals := func(p *world.PlayerInfo) int32 { return total(p, petMatchMedalID) }

	enter(rival)
	slot := &match.slots[0]
	slot.Pc1CharID, slot.Pc2CharID, slot.Pet1ID, slot.Pet2ID = 0, slot.Pc1CharID, 0, slot.Pet1ID
	enter(f.owner)
	if slot.Status != pmStatusPlaying || slot.Pc1CharID != f.owner.CharID {
		t.Fatalf("應補上第一位：%+v", slot)
	}
	ws.GetPet(slot.Pet1ID).Dead = true
	match.TickPetMatches()
	if medals(rival) != 3 || medals(f.owner) != 1 {
		t.Fatalf("獎牌 %d/%d", medals(f.owner), medals(rival))
	}
	match.giveMedal(nil, 0, true)
	f.deps.ItemCreate = refuseItems{}
	rival.MapID = petMatchMapIDs[0]
	match.giveMedal(rival, 0, true)
	if medals(rival) != 3 {
		t.Fatal("放不下就沒有獎牌")
	}
}

// 回血：絕對屏障中不回；血盟小屋與地下盟屋多回；扣血剛好抵掉回復時沒有變化。
func TestRegenHouseAndBarrier(t *testing.T) {
	w := newFullWorld(t)
	w.deps.Config.Gameplay.HouseHPRBonus, w.deps.Config.Gameplay.HouseMPRBonus = 7, 9
	regen := NewRegenSystem(w.deps.World, w.deps.Scripting, w.deps.Houses, w.deps.Config)
	p := w.player(t, 1, "甲")
	p.Con, p.Wis, p.Food = 10, 10, 100
	turn := func() (int32, int32) {
		hp, mp := p.HP, p.MP
		p.RegenHPAcc = 1000
		regen.tickHPRegen(p)
		regen.tickMPRegen(p)
		w.drain()
		return p.HP - hp, p.MP - mp
	}
	hp, mp := turn()
	p.MapID = 5068
	if hp2, mp2 := turn(); hp2 != hp+7 || mp2 != mp+9 {
		t.Fatalf("盟屋裡應多回 7 與 9：%d→%d、%d→%d", hp, hp2, mp, mp2)
	}
	p.AbsoluteBarrier = true
	if hp, mp := turn(); hp != 0 || mp != 0 {
		t.Fatal("絕對屏障中不回復")
	}
	p.AbsoluteBarrier = false

	// 水下扣血：回復剛好補滿扣掉的，畫面上沒有變化
	p.MapID = 4
	regen.isUnderwater = func(int16) bool { return true }
	p.HP = 500
	p.HPR = 0
	base, _ := turn()
	p.HP, p.HPR = 500, int16(-base)
	if got, _ := turn(); got != 0 {
		t.Fatalf("應該剛好抵掉：%d", got)
	}
	p.MP, p.MPR = 0, -1000
	if _, mp := turn(); mp != 0 {
		t.Fatalf("魔力不會變成負的：%d", mp)
	}
}

// 火牢最多 24 格；沒有樣板時不生成地面效果。
func TestFireWallLimit(t *testing.T) {
	d := newDuel(t)
	p := d.caster
	skill := d.deps.Skills.Get(58)
	for i := range int32(24) {
		d.deps.World.AddGroundEffect(&world.GroundEffect{ID: world.NextGroundEffectID(), Type: world.GroundEffectFireWall,
			OwnerCharID: p.CharID, X: p.X - 5 + i%8, Y: p.Y + 5 + i/8, MapID: p.MapID, TicksLeft: 100})
	}
	d.skill.spawnFireWallEffects(p, skill, p.X+8, p.Y)
	if n := d.skill.countOwnerFireWalls(p); n != 24 {
		t.Fatalf("最多 24 格：%d", n)
	}
	npcs := d.deps.Npcs
	d.deps.Npcs = &data.NpcTable{}
	d.skill.spawnGroundEffect(p, skill, fireWallNpcID, world.GroundEffectFireWall, p.X, p.Y)
	d.deps.Npcs = npcs
	if n := d.skill.countOwnerFireWalls(p); n != 24 {
		t.Fatal("沒有樣板不能生成")
	}
}

// 地面效果的範圍：立方只影響 3 格內、安全區內的人不受影響；火牢不燒同血盟的人，睡著的人會被燒醒。
func TestGroundEffectReach(t *testing.T) {
	d := newDuel(t)
	s := NewGroundEffectSystem(d.deps.World, d.deps)
	p, target := d.caster, d.target
	target.HP, target.MaxHP = 500, 500
	cube := &world.GroundEffect{ID: world.NextGroundEffectID(), Type: world.GroundEffectCubeIgnition, SkillID: skillCubeIgnition,
		OwnerCharID: p.CharID, X: duelX, Y: duelY, MapID: 4, TicksLeft: 100}
	far := d.npc(t, 45008, duelX, duelY+5)
	d.place(target, duelX+5, duelY)
	s.applyCubePulse(cube)
	if far.HP != far.MaxHP || target.HP != 500 {
		t.Fatal("超過 3 格不受影響")
	}
	var x, y int32
	for x, y = 33442, 32797; !d.deps.MapData.IsSafetyZone(4, x, y); x-- {
	}
	d.place(target, x, y)
	cube.X, cube.Y = x, y
	s.applyCubePulse(cube)
	if target.HP != 500 {
		t.Fatal("安全區裡的人不受影響")
	}

	wall := &world.GroundEffect{ID: world.NextGroundEffectID(), Type: world.GroundEffectFireWall,
		OwnerCharID: p.CharID, OwnerClanID: 7, X: duelX + 1, Y: duelY, MapID: 4, Damage: 41, TicksLeft: 100}
	d.place(target, duelX+1, duelY)
	target.ClanID, target.Sleeped = 7, true
	s.applyFireWallDamage(wall)
	if target.HP != 500 || !target.Sleeped {
		t.Fatal("不燒同血盟的人")
	}
	target.ClanID = 8
	s.applyFireWallDamage(wall)
	if target.HP == 500 || target.Sleeped {
		t.Fatal("睡著的人應被燒醒")
	}
}

// 交易：寫不進交易紀錄就取消並歸還；負的強化值也看得到；堆疊的道具與金幣併進原有的。
func TestTradeWALAndStacks(t *testing.T) {
	s, deps, a, b := newTradeFlow(t)
	deps.WALRepo = persist.NewWALRepo(closedDB(t))
	potion := give(t, deps, a, itemPotion, 10)
	give(t, deps, b, itemPotion, 1)
	dagger := give(t, deps, a, itemDagger, 1)
	dagger.EnchantLvl = -1
	give(t, deps, b, world.AdenaItemID, 500)
	trade := func() {
		openTrade(s, a, b)
		s.AddItem(a.Session, a, potion.ObjectID, 4)
		s.AddItem(a.Session, a, a.Inv.FindByItemID(itemDagger).ObjectID, 1)
		s.AddItem(b.Session, b, 0, 300)
		s.Accept(a.Session, a)
		s.Accept(b.Session, b)
		drainSkillTestPackets(a.Session)
		drainSkillTestPackets(b.Session)
	}
	trade()
	if total(a, itemPotion) != 10 || total(a, itemDagger) != 1 || total(b, world.AdenaItemID) != 500 || a.TradePartnerID != 0 {
		t.Fatal("紀錄寫不進去要取消交易並歸還")
	}
	deps.WALRepo = nil
	trade()
	if total(a, itemPotion) != 6 || total(b, itemPotion) != 5 || total(b, itemDagger) != 1 || total(a, world.AdenaItemID) != 300 {
		t.Fatalf("成交後 甲 %d 乙 %d", total(a, itemPotion), total(b, itemPotion))
	}

	// 上架中的道具不能拿來交易；甲給乙金幣
	openTrade(s, a, b)
	s.AddItem(a.Session, a, 0, 100)
	s.Accept(a.Session, a)
	s.Accept(b.Session, b)
	if total(b, world.AdenaItemID) != 300 {
		t.Fatalf("乙應收到金幣：%d", total(b, world.AdenaItemID))
	}
}

// 陷阱：旁邊擠滿時怪物出現在腳下；傷害 0 的毒與沒有技能的陷阱沒有作用；沒有指定時間時用技能原本的時間；
// 探測只解除範圍內的陷阱。
func TestTrapEdgeCases(t *testing.T) {
	d := newDuel(t)
	s := d.deps.Trap.(*TrapSystem)
	p := d.caster
	for x := p.X - 5; x <= p.X+5; x++ {
		for y := p.Y - 5; y <= p.Y+5; y++ {
			if !d.deps.World.IsOccupied(x, y, 4, 0) {
				d.npc(t, 45008, x, y)
			}
		}
	}
	if x, y := s.trapMonsterLocation(p); x != p.X || y != p.Y {
		t.Fatalf("擠滿時應在腳下：%d,%d", x, y)
	}
	trap := &world.TrapInstance{Template: &data.TrapTemplate{PoisonType: 1}, X: p.X, Y: p.Y, MapID: 4, Alive: true}
	s.trapPoison(p.Session, p, trap)
	s.trapSkill(p, trap)
	if p.PoisonType != 0 || len(p.ActiveBuffs) != 0 {
		t.Fatal("沒有設定的陷阱沒有作用")
	}
	trap.Template.SkillID = 26
	s.trapSkill(p, trap)
	if !p.HasBuff(26) {
		t.Fatal("陷阱應施放技能")
	}

	d.deps.TrapMgr = world.NewTrapManager(&data.TrapData{
		Templates: map[int32]*data.TrapTemplate{1: {}},
		Spawns:    []data.TrapSpawn{{TrapID: 1, MapID: 4, X: p.X + 3, Y: p.Y, Count: 1}},
	}, nil)
	s.DetectTraps(p.Session, p, 1)
	if len(d.deps.TrapMgr.GetTrapsAt(p.X+3, p.Y, 4)) != 1 {
		t.Fatal("超過探測距離的陷阱不會解除")
	}
	s.DetectTraps(p.Session, p, 3)
	if len(d.deps.TrapMgr.GetTrapsAt(p.X+3, p.Y, 4)) != 0 {
		t.Fatal("範圍內的陷阱應解除")
	}
}

// 倉庫：資料庫讀不到時不打開血盟倉庫；領不存在的道具沒有反應；疊不下的先跳過。
func TestWarehouseFailures(t *testing.T) {
	s, deps := newWarehouseFlow(t)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	give(t, deps, p, world.AdenaItemID, 1000)
	potion := give(t, deps, p, itemPotion, 10)
	order := func(op byte, objID, qty int32) {
		t.Helper()
		b := packet.NewWriterWithOpcode(0)
		b.WriteD(objID)
		b.WriteD(qty)
		r := packet.NewReader(b.RawBytes())
		if op == opDeposit {
			s.handleWarehouseDeposit(sess, r, 1, p, handler.WhTypePersonal)
		} else {
			s.handleWarehouseWithdraw(sess, r, 1, p, handler.WhTypePersonal)
		}
		drainSkillTestPackets(sess)
	}
	if err := s.loadWarehouseCache(sess, p, handler.WhTypePersonal); err != nil {
		t.Fatal(err)
	}
	order(opDeposit, potion.ObjectID, 99) // 超過手上的數量就全部存
	if total(p, itemPotion) != 0 {
		t.Fatal("應全部存入")
	}
	if err := s.loadWarehouseCache(sess, p, handler.WhTypePersonal); err != nil {
		t.Fatal(err)
	}
	wc := cached(p, itemPotion)
	order(opWithdraw, 987654321, 1)
	pile := give(t, deps, p, itemPotion, 1)
	pile.Count, pile.Weight = world.MaxStackCount, 0
	order(opWithdraw, wc.TempObjID, 5)
	if cached(p, itemPotion) == nil || cached(p, itemPotion).Count != 10 || total(p, world.AdenaItemID) != 1000 {
		t.Fatal("疊不下就不能領")
	}
	if got := warehouseCacheFromPersistItem(persist.WarehouseItem{ItemID: itemPotion}, nil); got.TempObjID == 0 {
		t.Fatal("沒有物件編號的舊資料要給新的編號")
	}

	clan := &world.ClanInfo{ClanID: 7, ClanName: "盟", LeaderID: p.CharID, Members: map[int32]*world.ClanMember{}}
	clan.Members[p.CharID] = &world.ClanMember{CharID: p.CharID, CharName: p.Name, Rank: world.ClanRankPrince}
	deps.World.Clans.AddClan(clan)
	p.ClanID, p.ClanName, p.ClanRank, p.Title = 7, "盟", world.ClanRankPrince, "盟主"
	deps.WarehouseRepo = persist.NewWarehouseRepo(closedDB(t))
	s.OpenClanWarehouse(sess, p, 1)
	if clan.WarehouseUsingCharID != 0 {
		t.Fatal("讀不到倉庫就不能占用")
	}
}

// 武器魔法波及：凍住的、傷害是 0 的、需要特定武器才打得動的怪不受影響。
func TestWeaponSpellSplashSkips(t *testing.T) {
	d := newDuel(t)
	p := d.caster
	d.arm(t, p)
	frozen, sealed, open := d.npc(t, 45008, duelX+2, duelY), d.npc(t, 45008, duelX+2, duelY+1), d.npc(t, 45008, duelX+2, duelY-1)
	mobs := []*world.NpcInfo{frozen, sealed, open}
	for _, n := range mobs {
		n.HP, n.MaxHP = 1_000_000, 1_000_000
	}
	frozen.AddDebuff(50, 100)
	sealed.WeaponRequired = 99999
	spell := weaponSpell{area: 5}
	spell.show(p, open.ID, open.X, open.Y, nil)
	spell.splashNpcs(d.deps, p, 0, p.X, p.Y, nil)
	if open.HP != open.MaxHP {
		t.Fatal("傷害 0 不影響")
	}
	spell.damage = 100
	spell.splashNpcs(d.deps, p, 0, p.X, p.Y, nil)
	if frozen.HP != frozen.MaxHP || sealed.HP != sealed.MaxHP || open.HP == open.MaxHP {
		t.Fatalf("凍住 %d、要特定武器 %d、一般 %d", frozen.HP, sealed.HP, open.HP)
	}
	if got := weaponMagicReduction(p, 1000, 0, 100); got != 0 {
		t.Fatalf("魔防太高時傷害是 0：%v", got)
	}
}
