package handler

import (
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/data"
	gonet "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// calls 記下替身被叫了哪些方法。
type calls struct{ got []string }

func (c *calls) add(s string) { c.got = append(c.got, s) }

func (c *calls) expect(t *testing.T, what string, want ...string) {
	t.Helper()
	if !slices.Equal(c.got, want) {
		t.Errorf("%s：呼叫了 %v，應該是 %v", what, c.got, want)
	}
	c.got = nil
}

type petSpy struct {
	PetLifecycleManager
	*calls
}

func (s petSpy) UsePetCollar(*gonet.Session, *world.PlayerInfo, *world.InvItem) { s.add("項圈") }
func (s petSpy) HandlePetAction(_ *gonet.Session, _ *world.PlayerInfo, _ *world.PetInfo, action string) {
	s.add("命令 " + action)
}
func (s petSpy) HandlePetNameChange(_ *gonet.Session, _ *world.PlayerInfo, _ int32, name string) {
	s.add("改名 " + name)
}
func (s petSpy) TameNpc(*gonet.Session, *world.PlayerInfo, *world.NpcInfo) { s.add("馴服") }
func (s petSpy) UsePetItem(_ *gonet.Session, _ *world.PetInfo, listNo int) {
	s.add("裝備 " + Itoa(int32(listNo)))
}

type npcSvcSpy struct {
	NpcServiceManager
	*calls
	refuse bool // 扣款與消耗都失敗
}

func (s npcSvcSpy) NpcPoly(*gonet.Session, *world.PlayerInfo, int32)                { s.add("變身") }
func (s npcSvcSpy) NpcUpgrade(*gonet.Session, *world.PlayerInfo, *data.ItemUpgrade) { s.add("升級") }
func (s npcSvcSpy) ConsumeAdena(*gonet.Session, *world.PlayerInfo, int32) bool {
	s.add("扣款")
	return !s.refuse
}
func (s npcSvcSpy) ConsumeItem(*gonet.Session, *world.PlayerInfo, int32, int32) bool {
	s.add("消耗")
	return !s.refuse
}
func (s npcSvcSpy) RepairWeapon(*gonet.Session, *world.PlayerInfo, *world.InvItem, int32) bool {
	s.add("修理")
	return !s.refuse
}

type skillSpy struct {
	SkillManager
	*calls
}

func (s skillSpy) CancelAllBuffs(*world.PlayerInfo)                    { s.add("消除") }
func (s skillSpy) TickPlayerBuffs(*world.PlayerInfo)                   { s.add("計時") }
func (s skillSpy) RemoveBuffAndRevert(*world.PlayerInfo, int32)        { s.add("移除") }
func (s skillSpy) ApplyBuffStats(*world.PlayerInfo, *world.ActiveBuff) {}

type raceSpy struct{ RaceManager }

func (raceSpy) IsManager(id int32) bool         { return id == 70041 }
func (raceSpy) TalkHTML() string                { return "maeno1" }
func (raceSpy) StatusPage() []string            { return []string{"RUNNER"} }
func (raceSpy) Shop(base *data.Shop) *data.Shop { return &data.Shop{NpcID: 70041} }

type rankingSpy struct{ RankingChecker }

func (rankingSpy) GetClanRanking() []RankingEntry {
	return []RankingEntry{{Name: "KINGDOM", Value: 26}}
}
func (rankingSpy) GetWealthRanking() []RankingEntry {
	return []RankingEntry{{Name: "RICH", Value: 900}}
}

type dungeonSpy struct {
	QuestWorldManager
	*calls
	inst *world.QuestInstance
}

func (s dungeonSpy) Exit(*world.PlayerInfo) bool { s.add("離開副本"); return true }
func (s dungeonSpy) Get(showID int32) *world.QuestInstance {
	if s.inst != nil && s.inst.ID == showID {
		return s.inst
	}
	return nil
}

type (
	fishSpy struct {
		FishingManager
		*calls
	}
	timerSpy struct {
		MapTimerManager
		*calls
	}
	partySpy struct {
		PartyManager
		*calls
	}
	trapSpy struct {
		TrapTriggerer
		*calls
	}
	statSpy  struct{ *calls }
	tradeSpy struct {
		TradeManager
		*calls
	}
	hauntedSpy struct {
		HauntedHouseManager
		*calls
	}
	hierarchSpy struct{ *calls }
	boxSpy      struct {
		ItemUseManager
		*calls
	}
	warehouseSpy struct {
		WarehouseManager
		*calls
	}
	craftSpy struct{ *calls }
)

func (s fishSpy) StopFishing(*world.PlayerInfo)             { s.add("收竿") }
func (s timerSpy) OnEnterTimedMap(*world.PlayerInfo, int16) { s.add("限時地圖") }
func (s partySpy) RefreshPositions(*world.PlayerInfo)       { s.add("隊伍位置") }
func (s trapSpy) TriggerTraps(*gonet.Session, *world.PlayerInfo, []*world.TrapInstance) {
	s.add("陷阱")
}
func (s statSpy) AllocStat(_ *gonet.Session, _ *world.PlayerInfo, name string) {
	s.add("配點 " + name)
}
func (s tradeSpy) InitiateTrade(*gonet.Session, *world.PlayerInfo, *world.PlayerInfo) {
	s.add("交易")
}
func (s hauntedSpy) AddMember(*gonet.Session, *world.PlayerInfo) { s.add("鬼屋") }
func (s hierarchSpy) UseHierarch(*gonet.Session, *world.PlayerInfo, *world.InvItem, *data.HierarchDef) {
	s.add("祭司")
}
func (s boxSpy) ConsumeBoxItem(*gonet.Session, *world.PlayerInfo, *world.InvItem) { s.add("開箱") }
func (s boxSpy) GiveBoxReward(_ *gonet.Session, _ *world.PlayerInfo, id int32, _, _ int32, _, _ int8, _ bool) {
	s.add("給 " + Itoa(id))
}
func (s boxSpy) ActivateVIP(*gonet.Session, *world.PlayerInfo, *world.InvItem, *data.ItemVIP) {
	s.add("VIP")
}
func (s boxSpy) BroadcastEffect(*gonet.Session, *world.PlayerInfo, int32) { s.add("特效") }
func (s warehouseSpy) SendClanWarehouseHistory(*gonet.Session, int32)     { s.add("倉庫紀錄") }
func (s craftSpy) HandleCraftEntry(*gonet.Session, *world.PlayerInfo, *world.NpcInfo, *data.CraftRecipe, string) {
	s.add("製作")
}
func (s craftSpy) ExecuteCraft(_ *gonet.Session, _ *world.PlayerInfo, _ *world.NpcInfo, r *data.CraftRecipe, n int32) {
	s.add("製作 " + r.Action + " " + Itoa(n))
}

// 封包處理只做檢查，真正的動作交給對應的系統，而且參數要對。
func TestHandlersDelegate(t *testing.T) {
	for name, tt := range map[string]struct {
		run  func(d *Deps, c *calls, p *world.PlayerInfo, s *gonet.Session)
		want []string
	}{
		"釣魚收竿": {func(d *Deps, c *calls, p *world.PlayerInfo, s *gonet.Session) {
			d.Fishing, p.Fishing = fishSpy{calls: c}, true
			HandleFishClick(s, wire(), d)
		}, []string{"收竿"}},
		"限時地圖": {func(d *Deps, c *calls, p *world.PlayerInfo, s *gonet.Session) {
			d.MapTimer = timerSpy{calls: c}
			OnEnterTimedMap(s, p, 53, d)
		}, []string{"限時地圖"}},
		"隊伍位置": {func(d *Deps, c *calls, p *world.PlayerInfo, _ *gonet.Session) {
			d.Party = partySpy{calls: c}
			RefreshPartyPositions(p, d)
		}, []string{"隊伍位置"}},
		"踩到陷阱": {func(d *Deps, c *calls, p *world.PlayerInfo, s *gonet.Session) {
			d.Trap = trapSpy{calls: c}
			handleTrapTrigger(s, p, nil, d)
		}, []string{"陷阱"}},
		"配點": {func(d *Deps, c *calls, p *world.PlayerInfo, s *gonet.Session) {
			d.StatAlloc, p.Level = statSpy{c}, 60
			handleStatAlloc(s, 1, 1, wire("str"), d)                 // 不是配點
			handleStatAlloc(s, statAllocAttrCode, 0, wire("str"), d) // 按了取消
			handleStatAlloc(s, statAllocAttrCode, 1, wire("str"), d)
			p.Dead = true
			handleStatAlloc(s, statAllocAttrCode, 1, wire("dex"), d) // 死亡不能配點
		}, []string{"配點 str"}},
		"面對面交易": {func(d *Deps, c *calls, p *world.PlayerInfo, s *gonet.Session) {
			d.Trade = tradeSpy{calls: c}
			other := joinWorld(t, d, 2, "乙")
			p.Heading, other.Heading = 2, 6
			HandleAskTrade(s, wire(), d)
		}, []string{"交易"}},
		"鬼屋報名": {func(d *Deps, c *calls, p *world.PlayerInfo, s *gonet.Session) {
			d.HauntedHouse = hauntedSpy{calls: c}
			enterHauntedHouse(s, p, d)
		}, []string{"鬼屋"}},
		"效果計時與消除": {func(d *Deps, c *calls, p *world.PlayerInfo, _ *gonet.Session) {
			d.Skill = skillSpy{calls: c}
			TickPlayerBuffs(p, d)
			cancelAllBuffs(p, d)
		}, []string{"計時", "消除"}},
		"NPC 變身與升級": {func(d *Deps, c *calls, p *world.PlayerInfo, s *gonet.Session) {
			d.NpcSvc = npcSvcSpy{calls: c}
			handleNpcPoly(s, p, 1, d)
			handleItemUpgrade(s, p, &data.ItemUpgrade{}, d)
		}, []string{"變身", "升級"}},
		"寵物改名": {func(d *Deps, c *calls, p *world.PlayerInfo, s *gonet.Session) {
			d.PetLife, p.TempID = petSpy{calls: c}, 5
			HandleAttr(s, wire(uint16(325), byte(1), "WOLF"), d)
		}, []string{"改名 WOLF"}},
	} {
		t.Run(name, func(t *testing.T) {
			deps, p, sess := soloDeps(t)
			c := &calls{}
			tt.run(deps, c, p, sess)
			c.expect(t, name, tt.want...)
		})
	}
}

// 只剩召喚獸或寵物時，解散一隻之後要把控制介面換到另一隻。
func TestCompanionCommands(t *testing.T) {
	deps, p, sess := soloDeps(t)
	if !commandCompanions(sess, p, "stay", deps) {
		t.Error("命令已處理")
	}
	c := &calls{}
	deps.PetLife = petSpy{calls: c}
	pet := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: 1, MapID: 4, X: 33001, Y: 33000, HP: 1, MaxHP: 1}
	other := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: 1, MapID: 4, X: 33001, Y: 33000, HP: 1, MaxHP: 1}
	deps.World.AddPet(other)
	handlePetAction(sess, p, pet, "dismiss", deps)
	c.expect(t, "解散", "命令 dismiss")
	if !hasHandlerOpcode(sent(sess), packet.S_OPCODE_PUT_OBJECT) {
		t.Error("沒有換到另一隻寵物")
	}
	deps.World.RemovePet(other.ID)
	deps.World.AddSummon(&world.SummonInfo{ID: world.NextNpcID(), OwnerCharID: 1, MapID: 4, X: 33001, Y: 33000, HP: 1, MaxHP: 1})
	refreshCompanion(sess, p, deps)
	if !hasHandlerOpcode(sent(sess), packet.S_OPCODE_PUT_OBJECT) {
		t.Error("沒有換到召喚獸")
	}
}

func TestPetWindows(t *testing.T) {
	deps, _, sess := soloDeps(t)
	c := &calls{}
	deps.PetLife = petSpy{calls: c}
	pet := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: 1, MapID: 4, X: 33001, Y: 33000}
	deps.World.AddPet(pet)
	HandlePetMenu(sess, wire(pet.ID), deps)
	if len(sent(sess)) == 0 {
		t.Error("沒有打開寵物背包")
	}
	HandleUsePetItem(sess, wire(byte(0), pet.ID, byte(3)), deps)
	c.expect(t, "寵物裝備", "裝備 3")
}

func TestGiveItemToNpc(t *testing.T) {
	deps, p, sess := soloDeps(t)
	c := &calls{}
	deps.PetLife, deps.NpcSvc = petSpy{calls: c}, npcSvcSpy{calls: c}
	var err error
	if deps.PetTypes, err = data.LoadPetTypeTable("../../data/yaml/pet_types.yaml"); err != nil {
		t.Fatal(err)
	}
	const dog int32 = 45034 // 牧羊犬
	kind := deps.PetTypes.Get(dog)
	if kind == nil || !kind.CanTame() {
		t.Fatal("牧羊犬應該能馴服")
	}
	meat := p.Inv.AddItem(kind.TamingItemID, 1, "肉", 1, 1, true, 1)
	npc := &world.NpcInfo{ID: 900, NpcID: dog, MapID: 4, X: 33001, Y: 33001, HP: 1, MaxHP: 9}
	deps.World.AddNpc(npc)
	doll := &world.DollInfo{ID: world.NextNpcID(), OwnerCharID: 1, ItemObjID: meat.ObjectID, MapID: 4, X: 33001, Y: 33000}
	deps.World.AddDoll(doll)
	give := func() { HandleGiveItem(sess, wire(npc.ID, uint16(0), uint16(0), meat.ObjectID, int32(1)), deps) }
	give()
	if !hasHandlerServerMessage(sent(sess), 1181) {
		t.Error("跟在身邊的娃娃不能給出去")
	}
	deps.World.RemoveDoll(doll.ID)
	give()
	c.expect(t, "馴服", "消耗", "馴服")
}

func TestRaceManager(t *testing.T) {
	deps, _, sess := soloDeps(t)
	deps.Shops, _ = data.LoadShopTable("../../data/yaml/shop_list.yaml")
	deps.Race = raceSpy{}
	npc := &world.NpcInfo{ID: 900, NpcID: 70041, MapID: 4, X: 33000, Y: 33000}
	if !handleRaceTalk(sess, npc, 900, deps) || !anyContains(sent(sess), packet.S_OPCODE_HYPERTEXT, []byte("maeno1")) {
		t.Error("沒有賽跑對話")
	}
	if !handleRaceStatus(sess, npc, 900, "status", deps) || !anyContains(sent(sess), packet.S_OPCODE_HYPERTEXT, []byte("RUNNER")) {
		t.Error("沒有選手狀態")
	}
	if shop := shopFor(70041, deps); shop == nil || shop.NpcID != 70041 {
		t.Error("沒有本場彩券的商店")
	}
	if _, ok := PurchasePrice(nil, 1, deps); ok {
		t.Error("沒有商店就不收購")
	}
}

func TestRankingPages(t *testing.T) {
	deps, p, sess := soloDeps(t)
	deps.Ranking = rankingSpy{}
	for npcID, want := range map[int32]string{80028: "KINGDOM(26)", 80027: "RICH,900"} {
		handleRankingNpcTalk(sess, p, 900, &world.NpcInfo{NpcID: npcID}, deps)
		if !anyContains(sent(sess), packet.S_OPCODE_HYPERTEXT, []byte(want)) {
			t.Errorf("排行榜 %d 沒有 %s", npcID, want)
		}
	}
}

// 離開副本的地圖就退出副本；還在副本地圖裡就留著。
func TestSceneLeavesDungeon(t *testing.T) {
	deps, p, _ := soloDeps(t)
	c := &calls{}
	deps.QuestWorld = dungeonSpy{calls: c, inst: &world.QuestInstance{ID: 8, MapID: 9000}}
	p.ShowID = 8
	if got := SceneOn(p, 9000, deps); got != 8 {
		t.Errorf("還在副本裡，ShowID = %d", got)
	}
	c.expect(t, "還在副本")
	if got := SceneOn(p, 4, deps); got != 0 {
		t.Errorf("離開後 ShowID = %d", got)
	}
	c.expect(t, "離開", "離開副本")
}

func TestUseItemDelegates(t *testing.T) {
	deps, p, sess := soloDeps(t)
	c := &calls{}
	deps.ItemUse, deps.PetLife, deps.HierarchMgr = boxSpy{calls: c}, petSpy{calls: c}, hierarchSpy{c}
	var err error
	if deps.Hierarchs, err = data.LoadHierarchTable("../../data/yaml/hierarchs.yaml"); err != nil {
		t.Fatal(err)
	}
	if deps.ItemVIPs, err = data.LoadItemVIPTable(writeHandlerTestYAML(t, t.TempDir(), "vip.yaml", "items:\n  - {item_id: 40010, type: 1}\n")); err != nil {
		t.Fatal(err)
	}
	if deps.ItemVIPs.Get(40010) == nil {
		t.Fatal("VIP 表沒有讀到")
	}
	for id, want := range map[int32]string{40314: "項圈", 39007: "祭司", 40010: "VIP"} {
		item := p.Inv.AddItem(id, 1, "道具", 1, 1, false, 1)
		HandleUseItem(sess, useItemReader(item.ObjectID), deps)
		c.expect(t, Itoa(id), want)
	}
}

func TestOpenGiveAllBox(t *testing.T) {
	deps, p, sess := soloDeps(t)
	c := &calls{}
	deps.ItemUse = boxSpy{calls: c}
	var err error
	deps.ItemBoxes, err = data.LoadItemBoxTable(writeHandlerTestYAML(t, t.TempDir(), "box.yaml",
		"all_items:\n  - {box_item_id: 1, get_item_id: 40308, count: 5}\n  - {box_item_id: 1, get_item_id: 40010, count: 1}\n"+
			"  - {box_item_id: 2, get_item_id: 40010, count: 1, use_type: 2}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(deps.ItemBoxes.GetBoxAll(1)) != 2 {
		t.Fatal("寶箱表沒有讀到")
	}
	p.Inv.AddItem(world.AdenaItemID, 1, "金幣", 1, 0, true, 1)
	open := func(id int32) [][]byte {
		if !openItemBox(sess, p, &world.InvItem{ItemID: id, Count: 1}, deps) {
			t.Error("這是寶箱")
		}
		return sent(sess)
	}
	open(1)
	c.expect(t, "全給型寶箱", "開箱", "給 40308", "給 40010")
	if !hasHandlerServerMessage(open(2), 264) {
		t.Error("職業不符要提示")
	}
	for len(p.Inv.Items) < world.MaxInventorySize {
		p.Inv.AddItem(1, 1, "劍", 1, 1, false, 1)
	}
	if !hasHandlerServerMessage(open(1), 263) {
		t.Error("背包放不下要提示")
	}
	c.expect(t, "放不下與職業不符都不能消耗寶箱")
}

type itemUseSpy struct {
	ItemUseManager
	*calls
}

func (s itemUseSpy) GiveDrops(*world.PlayerInfo, *world.NpcInfo) { s.add("掉寶") }

func TestDropsGoThroughItemUse(t *testing.T) {
	c := &calls{}
	GiveDrops(nil, nil, &Deps{}) // 沒有接上時什麼都不做
	GiveDrops(nil, nil, &Deps{ItemUse: itemUseSpy{calls: c}})
	c.expect(t, "打倒怪物", "掉寶")
}
