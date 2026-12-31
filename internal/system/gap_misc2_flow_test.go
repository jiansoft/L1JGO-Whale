package system

// 職業名稱、賽道柵欄、NPC 喊話、變身名稱與守衛行為。

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

func TestCraftClassNames(t *testing.T) {
	seen := map[string]bool{}
	for id := int32(1); id <= 8; id++ {
		name := classIDToStr(id)
		if name == "" || seen[name] {
			t.Errorf("職業 %d：%q", id, name)
		}
		seen[name] = true
	}
	if classIDToStr(0) != "" || classIDToStr(99) != "" {
		t.Error("未知職業應為空字串")
	}
}

func TestRaceDoorsShoutAndNpcChat(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	race := NewBugBearRaceSystem(w.deps.World, w.deps.MapData, w.deps, nil)
	var doors []*world.DoorInfo
	for _, doorID := range []int32{807, 808, 812, 813} {
		d := &world.DoorInfo{ID: world.NextDoorID(), DoorID: doorID, MapID: raceMapID, X: 33500, Y: 32800}
		w.deps.World.AddDoor(d)
		doors = append(doors, d)
	}
	closed := doors[1].OpenStatus
	race.setDoors(true)
	if doors[1].OpenStatus == closed || doors[2].OpenStatus == closed || doors[0].OpenStatus != closed || doors[3].OpenStatus != closed {
		t.Fatal("只應開啟 808–812 的柵欄")
	}
	race.setDoors(false)

	npc := w.npc(t, 45005, p.X+1, p.Y)
	chat := NewNpcChatSystem(w.deps.World, w.deps)
	for _, nameID := range []string{"", "$123"} {
		npc.NameID = nameID
		p.Session.FlushOutput()
		w.drain()
		race.shout(npc, "開跑")
		chat.broadcastNpcChat(npc, &data.NpcChat{IsWorldChat: true}, "$1")
		chat.broadcastNpcChat(npc, &data.NpcChat{IsShout: true}, "$1")
		chat.broadcastNpcChat(npc, &data.NpcChat{}, "$1")
		p.Session.FlushOutput()
		if p.Session.OutQueue.Len() == 0 {
			t.Fatal("附近玩家應收到喊話")
		}
	}
}

func TestPolySkillRejectsUnknownOrTooHigh(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	s := w.deps.Polymorph.(*PolymorphSystem)
	p.Level = 1
	for _, name := range []string{"", "沒有這種怪", "death knight", "black knight"} {
		p.PendingPolySkill = true
		s.UsePolySkill(p.Session, p, name)
		if p.PolyID != 0 || p.PendingPolySkill {
			t.Fatalf("%q 不應變身", name)
		}
		w.drain()
	}
}

// 守衛追通緝犯：目標離開後放棄；近身時攻擊。
func TestGuardGivesUpOnGoneTarget(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	guard := w.npc(t, 45005, p.X+4, p.Y)
	guard.Impl, guard.AtkDmg, guard.Ranged = "L1Guard", 1, 0
	guard.SpawnX, guard.SpawnY = guard.X, guard.Y
	guard.AggroTarget = 999999
	w.npcAI.tickGuardAI(guard)
	if guard.AggroTarget != 0 {
		t.Fatal("目標不存在應放棄")
	}
	p.PKCount, p.LastPK = 5, new(time.Now())
	guard.AggroTarget = p.SessionID
	for range 100 {
		p.HP = p.MaxHP
		w.npcAI.tickGuardAI(guard)
		w.npcAI.Update(200 * time.Millisecond)
		w.drain()
	}
	if chebyshevDist(guard.X, guard.Y, p.X, p.Y) > 1 {
		t.Fatalf("守衛應追到身邊：%d,%d", guard.X, guard.Y)
	}
}

// 個人商店收購：賣得比持有多、收購額度已滿、店主背包已滿都不成交。
func TestPrivateShopSellEdgeRefusals(t *testing.T) {
	s, deps, owner, visitor := newShopFlow(t)
	give(t, deps, owner, world.AdenaItemID, 10_000)
	potion := give(t, deps, visitor, itemPotion, 3)
	dagger := give(t, deps, visitor, itemDagger, 1)
	sell := func(obj, n int32, order int) {
		s.ExecuteSell(visitor, owner, []handler.ShopSellOrder{{ItemObjID: obj, Count: n, Order: order}})
	}

	s.SetupShop(owner, nil, []*world.PrivateShopBuy{{ItemID: itemPotion, BuyTotal: 10, BuyPrice: 5}}, nil)
	sell(potion.ObjectID, 5, 0) // 只有 3 個
	if total(owner, itemPotion) != 0 {
		t.Fatal("持有不足不可成交")
	}
	sell(potion.ObjectID, 0, 0)
	s.SetupShop(owner, nil, []*world.PrivateShopBuy{{ItemID: itemPotion, BuyTotal: 2, BuyPrice: 5, BoughtCount: 2}, {ItemID: itemDagger, BuyTotal: 1, BuyPrice: 5}}, nil)
	sell(potion.ObjectID, 1, 0) // 額度已收滿
	if total(owner, itemPotion) != 0 {
		t.Fatal("額度已滿不可再收")
	}

	for id := int32(100); owner.Inv.Size() < world.MaxInventorySize && id < 90000; id++ {
		if info := deps.Items.Get(id); info != nil && !info.Stackable && id != itemDagger {
			owner.Inv.AddItem(id, 1, info.Name, info.InvGfx, info.Weight, false, 1)
		}
	}
	sell(dagger.ObjectID, 1, 1)
	if total(owner, itemDagger) != 0 || total(visitor, itemDagger) != 1 {
		t.Fatal("店主背包已滿不可成交")
	}
}

// 只有基本 GiveItem 的 ItemCreate（沒有選項版本）。
type plainItemCreate struct{ fail bool }

func (c plainItemCreate) GiveItem(_ *net.Session, _ *world.PlayerInfo, id, count int32) (*world.InvItem, bool) {
	return &world.InvItem{ItemID: id, Count: count}, !c.fail
}

// 開箱獎勵的各條路徑：選項版建立、基本版建立、建立失敗、需要祝福/強化時直接加入背包，以及全服公告。
func TestBoxRewardPathsAndBroadcast(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	other := w.player(t, 2, "乙")
	_ = other
	orig := w.deps.ItemCreate
	defer func() { w.deps.ItemCreate = orig }()
	iu := NewItemUseSystem(w.deps)

	for _, broadcast := range []bool{false, true} {
		w.deps.ItemCreate = orig
		iu.GiveBoxReward(p.Session, p, itemPotion, 1, 3, -1, 0, broadcast) // 選項版
		w.deps.ItemCreate = plainItemCreate{}
		iu.GiveBoxReward(p.Session, p, itemPotion, 2, 2, -1, 0, broadcast) // 基本版
		w.deps.ItemCreate = plainItemCreate{fail: true}
		iu.GiveBoxReward(p.Session, p, itemPotion, 1, 1, -1, 0, broadcast) // 建立失敗
		w.deps.ItemCreate = plainItemCreate{}
		before := total(p, itemDagger)
		iu.GiveBoxReward(p.Session, p, itemDagger, 1, 1, 0, 3, broadcast) // 基本版無法指定強化 → 直接放入背包
		if total(p, itemDagger) != before+1 {
			t.Fatalf("廣播=%v：強化道具應直接加入背包", broadcast)
		}
		w.deps.ItemCreate = nil
		iu.GiveBoxReward(p.Session, p, itemPotion, 1, 1, -1, 0, broadcast)
		iu.GiveBoxReward(p.Session, p, itemPotion, 0, 0, -1, 0, broadcast) // 數量不足 1 視為 1
		w.drain()
	}
}

// NPC 服務發放道具與精煉前的檢查：沒有建立器時略過、堆疊已有時不佔格、背包滿與超重都拒絕。
func TestNpcServiceReceiveChecks(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	svc := w.deps.NpcSvc.(*NpcServiceSystem)
	orig := w.deps.ItemCreate
	defer func() { w.deps.ItemCreate = orig }()

	w.deps.ItemCreate = nil
	if !svc.canReceiveNpcServiceItem(p.Session, p, itemPotion, 1) || !svc.canRefine(p.Session, p, nil, itemPotion, 1) {
		t.Fatal("沒有建立器時不做檢查")
	}
	w.deps.ItemCreate = orig
	if svc.canReceiveNpcServiceItem(p.Session, p, 999999999, 1) || svc.canReceiveNpcServiceItem(p.Session, p, itemPotion, 0) {
		t.Fatal("未知道具或數量為 0 不可領取")
	}
	if svc.canRefine(p.Session, p, nil, itemPotion, 0) || svc.canRefine(p.Session, p, nil, 999999999, 1) {
		t.Fatal("結晶數量為 0 或結晶未知不可精煉")
	}
	give(t, w.deps, p, itemPotion, 1)
	if !svc.canReceiveNpcServiceItem(p.Session, p, itemPotion, 5) || !svc.canRefine(p.Session, p, nil, itemPotion, 5) {
		t.Fatal("已有可堆疊的道具時不需新格子")
	}
	if !svc.canReceiveNpcServiceItem(p.Session, p, world.AdenaItemID, 100) {
		t.Fatal("金幣可領取")
	}

	// 背包放滿不可堆疊的道具
	for id := int32(100); p.Inv.Size() < world.MaxInventorySize && id < 90000; id++ {
		if info := w.deps.Items.Get(id); info != nil && !info.Stackable && id != itemDagger {
			p.Inv.AddItem(id, 1, info.Name, info.InvGfx, 0, false, 1)
		}
	}
	if svc.canReceiveNpcServiceItem(p.Session, p, itemDagger, 1) || svc.canRefine(p.Session, p, nil, itemDagger, 1) {
		t.Fatal("背包已滿")
	}
	// 非堆疊的結晶：每個都要佔一格
	p.Inv = world.NewInventory()
	if svc.canReceiveNpcServiceItem(p.Session, p, itemDagger, world.MaxInventorySize+1) || svc.canRefine(p.Session, p, nil, itemDagger, int32(world.MaxInventorySize+1)) {
		t.Fatal("非堆疊道具的數量超過背包格數")
	}

	// 超重
	p.Str, p.Con = 1, 1
	heavy := int32(0)
	for id := int32(1); id < 90000 && heavy == 0; id++ {
		if info := w.deps.Items.Get(id); info != nil && info.Stackable && info.Weight > 0 {
			heavy = id
		}
	}
	if heavy != 0 && (svc.canReceiveNpcServiceItem(p.Session, p, heavy, 2_000_000_000) || svc.canRefine(p.Session, p, nil, heavy, 2_000_000_000)) {
		t.Fatal("超重不可領取")
	}
	w.drain()
}

// 夏納的變身卷軸：每種卷軸、職業與性別的組合；不在表內的道具、不存在的職業或性別都沒有對應形態。
func TestDirectPolyScrollCombinations(t *testing.T) {
	scrolls := []int32{
		handler.ItemSharnaPolyLevel30, handler.ItemSharnaPolyLevel40, handler.ItemSharnaPolyLevel52,
		handler.ItemSharnaPolyLevel55, handler.ItemSharnaPolyLevel60, handler.ItemSharnaPolyLevel65, handler.ItemSharnaPolyLevel70,
	}
	found := 0
	for _, scroll := range scrolls {
		wantLevel := directSharnaMinLevel(scroll)
		if wantLevel == 0 {
			t.Fatalf("卷軸 %d 沒有等級需求", scroll)
		}
		for class := int16(-1); class <= 8; class++ {
			for sex := int16(-1); sex <= 2; sex++ {
				info, ok := directPolyScrollInfo(&world.PlayerInfo{ClassType: class, Sex: sex}, scroll)
				if ok {
					found++
					if info.PolyID == 0 || info.MinLevel != wantLevel {
						t.Fatalf("卷軸 %d 職業 %d 性別 %d：%+v", scroll, class, sex, info)
					}
				} else if info != nil {
					t.Fatalf("失敗時不應回傳資料：%+v", info)
				}
			}
		}
	}
	if found == 0 {
		t.Fatal("每種卷軸至少有一組合法的職業與性別")
	}
	if _, ok := directPolyScrollInfo(&world.PlayerInfo{}, 1); ok || directSharnaMinLevel(1) != 0 {
		t.Fatal("非夏納卷軸沒有對應形態")
	}
	for _, mapID := range []int16{5300, 9000, 9100, 9101, 9102, 9202} {
		if !isDirectPolyBannedMap(mapID) {
			t.Errorf("地圖 %d 應禁止變身", mapID)
		}
	}
	if isDirectPolyBannedMap(4) {
		t.Fatal("一般地圖可以變身")
	}
}

// 技能書：旁人看見學習特效、疊在一起的書只消耗一本、缺少技能或名稱不符的書不會學到任何東西。
func TestSpellBookLearningVariants(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	watcher := w.player(t, 2, "乙")
	watcher.X, watcher.Y = p.X+1, p.Y
	iu := w.deps.ItemUse.(*ItemUseSystem)
	resetPlayer(p, 3)
	p.Level = 99

	var book *data.ItemInfo
	for id := int32(40000); id < 50000 && book == nil; id++ {
		info := w.deps.Items.Get(id)
		if info == nil || extractSkillName(info.Name) == "" || w.deps.Skills.GetByName(extractSkillName(info.Name)) == nil {
			continue
		}
		if w.deps.SpellbookReqs.GetLevelReq(p.ClassType, id) > 0 {
			book = info
		}
	}
	if book == nil {
		t.Fatal("資料中應有法師可學的技能書")
	}
	stack := give(t, w.deps, p, book.ItemID, 1)
	spare := give(t, w.deps, p, book.ItemID, 1)
	known, before := len(p.KnownSpells), total(p, book.ItemID)
	iu.UseSpellBook(p.Session, p, stack, book)
	if len(p.KnownSpells) != known+1 || total(p, book.ItemID) != before-1 {
		t.Fatalf("學到 %d 個，%d→%d 本", len(p.KnownSpells)-known, before, total(p, book.ItemID))
	}
	iterm := total(p, book.ItemID)
	iu.UseSpellBook(p.Session, p, spare, book) // 已學會
	if total(p, book.ItemID) != iterm {
		t.Fatal("已學會不可消耗")
	}
	iu.UseSpellBook(p.Session, p, stack, &data.ItemInfo{ItemID: book.ItemID, Name: "不是技能書"})
	iu.UseSpellBook(p.Session, p, stack, &data.ItemInfo{ItemID: book.ItemID, Name: spellBookPrefixes[0] + "不存在的魔法)"})
	w.drain()

	// 沒有道具資料的衝裝與鑑定目標
	for _, id := range []int32{999999, 0} {
		iu.EnchantItem(p.Session, reqBytes(id), p, stack, book)
		iu.IdentifyItem(p.Session, reqBytes(id), p, stack)
	}
	if iu.UseWhetstone(p.Session, nil, stack, 1) || iu.UseWhetstone(p.Session, p, nil, 1) || iu.UseWhetstone(p.Session, p, stack, 999999) {
		t.Fatal("條件不符不可使用磨刀石")
	}
}
