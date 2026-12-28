package system

import (
	"context"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

const (
	itemDagger  int32 = 1     // 不可堆疊
	itemPotion  int32 = 40010 // 可堆疊
	itemMithril int32 = 40494

	opDeposit, opWithdraw         byte = 2, 3
	opClanDeposit, opClanWithdraw byte = 4, 5
	opElfDeposit, opElfWithdraw   byte = 8, 9
	opCharDeposit, opCharWithdraw byte = 17, 18
)

func newWarehouseFlow(t *testing.T) (*WarehouseSystem, *handler.Deps) {
	t.Helper()
	db := newFlowDB(t)
	seedFlowChars(t, db, 1, 2, 3)
	deps := newFlowDeps(t)
	deps.WarehouseRepo = persist.NewWarehouseRepo(db)
	deps.Config.Gameplay.WarehousePersonalFee = 30
	deps.Config.Gameplay.WarehouseElfFee = 2
	return NewWarehouseSystem(deps), deps
}

// stored 回傳資料庫中某鍵值倉庫的道具：道具編號 → 各列數量。
func stored(t *testing.T, deps *handler.Deps, account string, whType int16) map[int32][]int32 {
	t.Helper()
	rows, err := deps.WarehouseRepo.Load(context.Background(), account, whType)
	if err != nil {
		t.Fatal(err)
	}
	out := map[int32][]int32{}
	for _, r := range rows {
		out[r.ItemID] = append(out[r.ItemID], r.Count)
	}
	return out
}

func cached(p *world.PlayerInfo, itemID int32) *world.WarehouseCache {
	for _, wc := range p.WarehouseItems {
		if wc.ItemID == itemID {
			return wc
		}
	}
	return nil
}

func TestWarehouseDepositAndWithdraw(t *testing.T) {
	s, deps := newWarehouseFlow(t)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	give(t, deps, p, world.AdenaItemID, 100)
	dagger := give(t, deps, p, itemDagger, 1)
	dagger.EnchantLvl = 7
	potion := give(t, deps, p, itemPotion, 50)

	s.OpenWarehouse(sess, p, 9000, handler.WhTypePersonal)
	s.HandleWarehouseOp(sess, dwords(dagger.ObjectID, 1, potion.ObjectID, 20), opDeposit, 2, p)
	if total(p, itemDagger) != 0 || total(p, itemPotion) != 30 {
		t.Fatalf("存入後背包 匕首=%d 藥水=%d", total(p, itemDagger), total(p, itemPotion))
	}
	// 可堆疊道具再次存入要併進同一列
	s.HandleWarehouseOp(sess, dwords(potion.ObjectID, 30), opDeposit, 1, p)
	got := stored(t, deps, "甲", handler.WhTypePersonal)
	if total(p, itemPotion) != 0 || len(got[itemPotion]) != 1 || got[itemPotion][0] != 50 || len(got[itemDagger]) != 1 {
		t.Fatalf("倉庫=%v 背包藥水=%d", got, total(p, itemPotion))
	}

	s.OpenWarehouseDeposit(sess, p, 9000, handler.WhTypePersonal)
	d, pt := cached(p, itemDagger), cached(p, itemPotion)
	// 領出數量超過庫存時只給庫存量；手續費每一種各收一次
	s.HandleWarehouseOp(sess, dwords(d.TempObjID, 1, pt.TempObjID, 999), opWithdraw, 2, p)
	if total(p, itemPotion) != 50 || total(p, itemDagger) != 1 || total(p, world.AdenaItemID) != 40 {
		t.Fatalf("領出後 藥水=%d 匕首=%d 金幣=%d", total(p, itemPotion), total(p, itemDagger), total(p, world.AdenaItemID))
	}
	if back := p.Inv.FindByItemID(itemDagger); back.EnchantLvl != 7 || back.ObjectID != dagger.ObjectID {
		t.Fatalf("領回的匕首要保留強化值與物件編號: %+v", back)
	}
	if got := stored(t, deps, "甲", handler.WhTypePersonal); len(got) != 0 || len(p.WarehouseItems) != 0 {
		t.Fatalf("倉庫應清空 db=%v cache=%d", got, len(p.WarehouseItems))
	}
}

func TestWarehousePartialWithdrawKeepsRemainder(t *testing.T) {
	s, deps := newWarehouseFlow(t)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	adena := give(t, deps, p, world.AdenaItemID, 30)
	potion := give(t, deps, p, itemPotion, 10)
	s.HandleWarehouseOp(sess, dwords(potion.ObjectID, 10), opDeposit, 1, p) // 未開視窗直接存入

	s.HandleWarehouseOp(sess, dwords(cached(p, itemPotion).TempObjID, 4), opWithdraw, 1, p)
	got := stored(t, deps, "甲", handler.WhTypePersonal)
	if total(p, itemPotion) != 4 || cached(p, itemPotion).Count != 6 || got[itemPotion][0] != 6 {
		t.Fatalf("部分領出 背包=%d 快取=%d db=%v", total(p, itemPotion), cached(p, itemPotion).Count, got)
	}
	if p.Inv.FindByObjectID(adena.ObjectID) != nil {
		t.Fatal("金幣剛好付完手續費，應從背包移除")
	}
	// 付不起手續費時整批不動
	s.HandleWarehouseOp(sess, dwords(cached(p, itemPotion).TempObjID, 6), opWithdraw, 1, p)
	if total(p, itemPotion) != 4 || stored(t, deps, "甲", handler.WhTypePersonal)[itemPotion][0] != 6 {
		t.Fatal("沒有手續費不可領出")
	}
}

// 付得起幾種就領幾種；拿不動的不給，也不收手續費；背包滿了仍能領身上已有的可堆疊道具。
func TestWarehouseWithdrawStopsAtFeeOrWeight(t *testing.T) {
	s, deps := newWarehouseFlow(t)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	dagger, potion := give(t, deps, p, itemDagger, 1), give(t, deps, p, itemPotion, 10)
	s.HandleWarehouseOp(sess, dwords(dagger.ObjectID, 1, potion.ObjectID, 9), opDeposit, 2, p)
	give(t, deps, p, world.AdenaItemID, 45)
	d, pt := cached(p, itemDagger).TempObjID, cached(p, itemPotion).TempObjID

	load := p.Inv.AddItem(99999998, 1, "重物", 0, world.PlayerMaxWeight(p)*1000, false, 1)
	drainSkillTestPackets(sess)
	s.HandleWarehouseOp(sess, dwords(pt, 9), opWithdraw, 1, p)
	if total(p, itemPotion) != 1 || total(p, world.AdenaItemID) != 45 || !hasServerMessage(drainSkillTestPackets(sess), 270) {
		t.Fatalf("太重時不可領出：藥水 %d 金幣 %d", total(p, itemPotion), total(p, world.AdenaItemID))
	}
	p.Inv.RemoveItem(load.ObjectID, 1)

	for p.Inv.Size() < world.MaxInventorySize {
		p.Inv.AddItem(99999998, 1, "佔位", 0, 0, false, 1)
	}
	s.HandleWarehouseOp(sess, dwords(pt, 4, d, 1), opWithdraw, 2, p)
	if total(p, itemPotion) != 5 || total(p, itemDagger) != 0 || total(p, world.AdenaItemID) != 15 {
		t.Fatalf("背包滿時只能領藥水：藥水 %d 匕首 %d 金幣 %d", total(p, itemPotion), total(p, itemDagger), total(p, world.AdenaItemID))
	}
	p.Inv.RemoveItem(p.Inv.FindByItemID(99999998).ObjectID, 1)
	give(t, deps, p, world.AdenaItemID, 20)
	drainSkillTestPackets(sess)
	s.HandleWarehouseOp(sess, dwords(d, 1, pt, 5), opWithdraw, 2, p)
	if total(p, itemDagger) != 1 || total(p, itemPotion) != 5 || total(p, world.AdenaItemID) != 5 || !hasServerMessage(drainSkillTestPackets(sess), 189) {
		t.Fatalf("錢只夠一種：匕首 %d 藥水 %d 金幣 %d", total(p, itemDagger), total(p, itemPotion), total(p, world.AdenaItemID))
	}
}

// 不能交易的道具只能放角色專屬倉庫，否則可以經由倉庫轉給同帳號的其他角色。
func TestWarehouseRejectsUntradeableItems(t *testing.T) {
	s, deps := newWarehouseFlow(t)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	var itemID int32
	for id := int32(40000); id < 50000; id++ {
		if info := deps.Items.Get(id); info != nil && !info.Tradeable && !info.Stackable {
			itemID = id
			break
		}
	}
	item := give(t, deps, p, itemID, 1)
	for _, op := range []byte{opDeposit, opElfDeposit} {
		drainSkillTestPackets(sess)
		s.HandleWarehouseOp(sess, dwords(item.ObjectID, 1), op, 1, p)
		if total(p, itemID) != 1 || !hasServerMessage(drainSkillTestPackets(sess), 210) {
			t.Fatalf("操作 %d：不可存入不能交易的道具", op)
		}
	}
	s.HandleWarehouseOp(sess, dwords(item.ObjectID, 1), opCharDeposit, 1, p)
	if total(p, itemID) != 0 {
		t.Fatal("角色專屬倉庫可以存")
	}
}

func TestWarehouseRejectsInvalidRequests(t *testing.T) {
	s, deps := newWarehouseFlow(t)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	give(t, deps, p, world.AdenaItemID, 1000)
	dagger := give(t, deps, p, itemDagger, 1)
	dagger.Equipped = true
	potion := give(t, deps, p, itemPotion, 5)

	s.HandleWarehouseOp(sess, dwords(dagger.ObjectID, 1), opDeposit, 1, p)     // 裝備中
	s.HandleWarehouseOp(sess, dwords(999999, 1), opDeposit, 1, p)              // 不存在的物件
	s.HandleWarehouseOp(sess, dwords(potion.ObjectID, 1), opDeposit, 101, p)   // 筆數超過上限
	s.HandleWarehouseOp(sess, dwords(potion.ObjectID, 1), 99, 1, p)            // 未知操作碼
	s.HandleWarehouseOp(sess, dwords(potion.ObjectID, 1), opElfWithdraw, 1, p) // 與目前開啟的倉庫不同
	if total(p, itemPotion) != 5 || total(p, itemDagger) != 1 || len(stored(t, deps, "甲", handler.WhTypePersonal)) != 0 {
		t.Fatalf("不合法的要求不應改變任何東西 背包藥水=%d", total(p, itemPotion))
	}

	// 負數量視為 1
	s.HandleWarehouseOp(sess, dwords(potion.ObjectID, -50), opDeposit, 1, p)
	if total(p, itemPotion) != 4 {
		t.Fatalf("負數量應視為 1，背包=%d", total(p, itemPotion))
	}
	s.HandleWarehouseOp(sess, dwords(cached(p, itemPotion).TempObjID-1, 1), opWithdraw, 1, p) // 倉庫裡沒有這樣東西
	if total(p, itemPotion) != 4 {
		t.Fatalf("清單上沒有的不可領出，背包=%d", total(p, itemPotion))
	}
	s.HandleWarehouseOp(sess, dwords(cached(p, itemPotion).TempObjID, -9), opWithdraw, 1, p)
	if total(p, itemPotion) != 5 {
		t.Fatalf("負數量領出應視為 1，背包=%d", total(p, itemPotion))
	}
	s.HandleWarehouseOp(sess, dwords(), opWithdraw, 0, p)
	s.HandleWarehouseOp(sess, dwords(), opWithdraw, 101, p)
	p2, sess2 := newFlowPlayer(t, deps, 2, "乙")
	s.HandleWarehouseOp(sess2, dwords(1, 1), opWithdraw, 1, p2) // 沒開過倉庫就要領
	if len(p2.Inv.Items) != 0 {
		t.Fatal("未開啟倉庫不可領出")
	}
}

// 倉庫滿了不能再放新的道具，但能疊的仍可放；已經超過上限的道具不受影響，0 代表不限制。
func TestWarehouseLimit(t *testing.T) {
	s, deps := newWarehouseFlow(t)
	deps.Config.Gameplay.WarehousePersonalLimit = 2
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	potion := give(t, deps, p, itemPotion, 10)
	var daggers []*world.InvItem
	for range 3 {
		daggers = append(daggers, give(t, deps, p, itemDagger, 1))
	}
	put := func(items ...*world.InvItem) {
		t.Helper()
		values := make([]int32, 0, 2*len(items))
		for _, it := range items {
			values = append(values, it.ObjectID, 1)
		}
		s.HandleWarehouseOp(sess, dwords(values...), opDeposit, len(items), p)
	}
	put(potion, daggers[0])
	drainSkillTestPackets(sess)
	put(daggers[1])
	if total(p, itemDagger) != 2 || !hasServerMessage(drainSkillTestPackets(sess), 75) {
		t.Fatalf("滿了要拒絕並說明，背包匕首=%d", total(p, itemDagger))
	}
	put(potion)
	if cached(p, itemPotion).Count != 2 {
		t.Fatal("能疊的道具不受上限影響")
	}
	deps.Config.Gameplay.WarehousePersonalLimit = 1
	put(daggers[1])
	if total(p, itemDagger) != 2 || len(p.WarehouseItems) != 2 {
		t.Fatal("已經超過上限的道具要保留，也不能再放")
	}
	deps.Config.Gameplay.WarehousePersonalLimit = 0
	put(daggers[1], daggers[2])
	if total(p, itemDagger) != 0 {
		t.Fatal("0 代表不限制")
	}

	deps.Config.Gameplay.WarehouseClanLimit = 3
	if personal, clan := s.warehouseLimit(handler.WhTypeElf), s.warehouseLimit(handler.WhTypeClan); personal != 0 || clan != 3 {
		t.Fatalf("精靈倉庫用個人上限、血盟倉庫另外設定：%d %d", personal, clan)
	}
}

func TestElfAndCharacterWarehouses(t *testing.T) {
	s, deps := newWarehouseFlow(t)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	potion := give(t, deps, p, itemPotion, 5)

	s.HandleWarehouseOp(sess, dwords(potion.ObjectID, 5), opElfDeposit, 1, p)
	elf := cached(p, itemPotion).TempObjID
	s.HandleWarehouseOp(sess, dwords(elf, 5), opElfWithdraw, 1, p)
	if total(p, itemPotion) != 0 {
		t.Fatal("沒有米索莉不可從精靈倉庫領出")
	}
	give(t, deps, p, itemMithril, 2)
	s.HandleWarehouseOp(sess, dwords(elf, 5), opElfWithdraw, 1, p)
	if total(p, itemPotion) != 5 || total(p, itemMithril) != 0 {
		t.Fatalf("精靈倉庫 藥水=%d 米索莉=%d", total(p, itemPotion), total(p, itemMithril))
	}

	potion = p.Inv.FindByItemID(itemPotion)
	s.HandleWarehouseOp(sess, dwords(potion.ObjectID, 5), opCharDeposit, 1, p)
	s.OpenWarehouse(sess, p, 9000, handler.WhTypeCharacter)
	if wc := cached(p, itemPotion); wc == nil || wc.Count != 5 {
		t.Fatalf("角色倉庫=%+v", p.WarehouseItems)
	}
}

func newFlowClan(t *testing.T, deps *handler.Deps, members ...*world.PlayerInfo) *world.ClanInfo {
	t.Helper()
	clan := &world.ClanInfo{ClanID: 77, ClanName: "測試血盟", Members: map[int32]*world.ClanMember{}}
	for _, p := range members {
		p.ClanID, p.ClanName, p.ClanRank = clan.ClanID, clan.ClanName, world.ClanRankPrince
		clan.Members[p.CharID] = &world.ClanMember{}
	}
	deps.World.Clans.AddClan(clan)
	return clan
}

func TestClanWarehousePermissionLockAndHistory(t *testing.T) {
	s, deps := newWarehouseFlow(t)
	a, sa := newFlowPlayer(t, deps, 1, "甲")
	b, sb := newFlowPlayer(t, deps, 2, "乙")
	outsider, so := newFlowPlayer(t, deps, 3, "丙")
	clan := newFlowClan(t, deps, a, b)

	s.OpenClanWarehouse(so, outsider, 9000)
	b.ClanRank = world.ClanRankPublic
	s.OpenClanWarehouse(sb, b, 9000)
	if outsider.WarehouseItems != nil || b.WarehouseItems != nil || clan.WarehouseUsingCharID != 0 {
		t.Fatal("無血盟或一般成員不可開啟")
	}
	b.ClanRank = world.ClanRankPrince

	s.OpenClanWarehouse(sa, a, 9000)
	s.OpenClanWarehouse(sb, b, 9000)
	if clan.WarehouseUsingCharID != a.CharID || b.WarehouseItems != nil {
		t.Fatalf("同時只能一人使用 鎖定者=%d", clan.WarehouseUsingCharID)
	}
	s.HandleWarehouseOp(sa, dwords(), opClanDeposit, 0, a) // 按取消
	if clan.WarehouseUsingCharID != 0 {
		t.Fatal("取消後應解除鎖定")
	}

	give(t, deps, a, world.AdenaItemID, 100)
	sealed := give(t, deps, a, itemDagger, 1)
	sealed.Bless = 129
	potion := give(t, deps, a, itemPotion, 5)
	s.OpenClanWarehouse(sa, a, 9000)
	s.HandleWarehouseOp(sa, dwords(sealed.ObjectID, 1, potion.ObjectID, 3), opClanDeposit, 2, a)
	if total(a, itemDagger) != 1 {
		t.Fatal("封印道具不可存入血盟倉庫")
	}
	s.HandleWarehouseOp(sa, dwords(potion.ObjectID, 2), opClanDeposit, 1, a) // 併入既有堆疊
	s.OpenClanWarehouse(sa, a, 9000)
	s.HandleWarehouseOp(sa, dwords(cached(a, itemPotion).TempObjID, 5), opClanWithdraw, 1, a)
	if total(a, itemPotion) != 5 || clan.WarehouseUsingCharID != 0 {
		t.Fatalf("血盟倉庫領回=%d 鎖定者=%d", total(a, itemPotion), clan.WarehouseUsingCharID)
	}
	history, err := deps.WarehouseRepo.LoadClanWarehouseHistory(context.Background(), clan.ClanID)
	if err != nil || len(history) != 3 {
		t.Fatalf("應有 3 筆紀錄 got=%d err=%v", len(history), err)
	}
	s.SendClanWarehouseHistory(sa, clan.ClanID)
	if got := drainSkillTestPackets(sa); len(got) == 0 {
		t.Fatal("應送出歷史紀錄封包")
	}
}

// 回歸測試。

func TestWarehouseStaleCacheCannotDuplicate(t *testing.T) {
	s, deps := newWarehouseFlow(t)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	give(t, deps, p, world.AdenaItemID, 100)
	potion := give(t, deps, p, itemPotion, 100)
	s.HandleWarehouseOp(sess, dwords(potion.ObjectID, 100), opDeposit, 1, p)
	wc := cached(p, itemPotion)
	// 資料庫端已被別處領走 90 個（例如網頁管理或另一條路徑）
	if err := deps.WarehouseRepo.Move(t.Context(), &persist.WarehouseVisit{
		Moves: []persist.WarehouseMove{{RowID: wc.DbID, Delta: -90}}, Snap: persist.InventorySnapshot{Inv: world.NewInventory()},
	}); err != nil {
		t.Fatal(err)
	}
	s.HandleWarehouseOp(sess, dwords(wc.TempObjID, 100), opWithdraw, 1, p)
	if got := total(p, itemPotion); got > 10 {
		t.Fatalf("資料庫只剩 10 個卻領到 %d 個", got)
	}
}

// 成員各自保有開啟時的快取；另一人領走後，舊快取不能再領到超出庫存的數量。
func TestClanWarehouseStaleMemberCacheCannotDuplicate(t *testing.T) {
	s, deps := newWarehouseFlow(t)
	a, sa := newFlowPlayer(t, deps, 1, "甲")
	b, sb := newFlowPlayer(t, deps, 2, "乙")
	newFlowClan(t, deps, a, b)
	give(t, deps, a, world.AdenaItemID, 100)
	give(t, deps, b, world.AdenaItemID, 100)
	potion := give(t, deps, a, itemPotion, 100)
	s.OpenClanWarehouse(sa, a, 9000)
	s.HandleWarehouseOp(sa, dwords(potion.ObjectID, 100), opClanDeposit, 1, a)

	s.OpenClanWarehouse(sb, b, 9000)
	s.HandleWarehouseOp(sb, dwords(), opClanDeposit, 0, b) // 按取消，快取留著
	s.OpenClanWarehouse(sa, a, 9000)
	s.HandleWarehouseOp(sa, dwords(cached(a, itemPotion).TempObjID, 90), opClanWithdraw, 1, a)
	s.HandleWarehouseOp(sb, dwords(cached(b, itemPotion).TempObjID, 100), opClanWithdraw, 1, b)

	if got := total(a, itemPotion) + total(b, itemPotion); got != 90 || total(b, world.AdenaItemID) != 100 {
		t.Fatalf("兩人合計=%d（應為 90），乙金幣=%d（沒領到不收費）", got, total(b, world.AdenaItemID))
	}
}

func TestClanWarehousePacketRechecksRankAndLock(t *testing.T) {
	s, deps := newWarehouseFlow(t)
	leader, sl := newFlowPlayer(t, deps, 1, "甲")
	low, sw := newFlowPlayer(t, deps, 2, "乙")
	newFlowClan(t, deps, leader, low)
	potion := give(t, deps, leader, itemPotion, 5)
	s.OpenClanWarehouse(sl, leader, 9000)
	s.HandleWarehouseOp(sl, dwords(potion.ObjectID, 5), opClanDeposit, 1, leader)

	low.ClanRank = world.ClanRankPublic
	give(t, deps, low, world.AdenaItemID, 100)
	s.HandleWarehouseOp(sw, dwords(0, 1), opClanDeposit, 1, low) // 讓伺服器載入快取
	if wc := cached(low, itemPotion); wc != nil {
		s.HandleWarehouseOp(sw, dwords(wc.TempObjID, 5), opClanWithdraw, 1, low)
	}
	if got := total(low, itemPotion); got != 0 {
		t.Fatalf("一般成員領走了 %d 個", got)
	}
}

func TestClanWarehousePacketRespectsLock(t *testing.T) {
	s, deps := newWarehouseFlow(t)
	a, sa := newFlowPlayer(t, deps, 1, "甲")
	b, sb := newFlowPlayer(t, deps, 2, "乙")
	clan := newFlowClan(t, deps, a, b)
	give(t, deps, b, world.AdenaItemID, 100)
	mine := give(t, deps, a, itemPotion, 5)
	other := give(t, deps, b, itemPotion, 5)
	s.HandleWarehouseOp(sa, dwords(mine.ObjectID, 5), opClanDeposit, 1, a)

	s.OpenClanWarehouse(sa, a, 9000)
	s.HandleWarehouseOp(sb, dwords(other.ObjectID, 5), opClanDeposit, 1, b) // 甲使用中
	if total(b, itemPotion) != 5 || clan.WarehouseUsingCharID != a.CharID {
		t.Fatalf("別人使用中不可存入 背包=%d 鎖定者=%d", total(b, itemPotion), clan.WarehouseUsingCharID)
	}
	listed := cached(a, itemPotion).TempObjID
	s.HandleWarehouseOp(sa, dwords(), opClanWithdraw, 0, a) // 按取消
	s.HandleWarehouseOp(sa, dwords(listed, 5), opClanWithdraw, 1, a)
	if total(a, itemPotion) != 0 {
		t.Fatal("取消後沒有重新開啟就不可領出")
	}

	// 使用中被降階：拒絕並解除鎖定
	s.OpenClanWarehouse(sa, a, 9000)
	a.ClanRank = world.ClanRankPublic
	s.HandleWarehouseOp(sa, dwords(cached(a, itemPotion).TempObjID, 5), opClanWithdraw, 1, a)
	if total(a, itemPotion) != 0 || clan.WarehouseUsingCharID != 0 {
		t.Fatalf("降階後不可領出 背包=%d 鎖定者=%d", total(a, itemPotion), clan.WarehouseUsingCharID)
	}
}

// 清單過期時併入一個已被別人領空的堆疊，道具不可消失。
func TestClanWarehouseDepositWithStaleListKeepsItems(t *testing.T) {
	s, deps := newWarehouseFlow(t)
	a, sa := newFlowPlayer(t, deps, 1, "甲")
	b, sb := newFlowPlayer(t, deps, 2, "乙")
	clan := newFlowClan(t, deps, a, b)
	give(t, deps, a, world.AdenaItemID, 100)
	mine := give(t, deps, a, itemPotion, 5)
	other := give(t, deps, b, itemPotion, 7)
	s.HandleWarehouseOp(sa, dwords(mine.ObjectID, 5), opClanDeposit, 1, a)

	s.OpenClanWarehouse(sb, b, 9000)
	s.HandleWarehouseOp(sb, dwords(), opClanDeposit, 0, b) // 乙手上留著清單
	s.OpenClanWarehouse(sa, a, 9000)
	s.HandleWarehouseOp(sa, dwords(cached(a, itemPotion).TempObjID, 5), opClanWithdraw, 1, a)
	s.HandleWarehouseOp(sb, dwords(other.ObjectID, 7), opClanDeposit, 1, b)

	rows := stored(t, deps, clan.ClanName, handler.WhTypeClan)[itemPotion]
	if len(rows) != 1 || rows[0] != 7 || total(b, itemPotion) != 0 {
		t.Fatalf("存入的 7 個應在倉庫 db=%v 背包=%d", rows, total(b, itemPotion))
	}
}

// 可堆疊道具只比道具編號合併，保留既有堆疊的祝福狀態。
// 這與原版一致（Java: L1Inventory.storeTradeItem → findItemId），不是缺陷。
func TestWarehouseStacksByItemIDLikeJava(t *testing.T) {
	s, deps := newWarehouseFlow(t)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	normal := give(t, deps, p, itemPotion, 5)
	s.HandleWarehouseOp(sess, dwords(normal.ObjectID, 5), opDeposit, 1, p)
	cursed := give(t, deps, p, itemPotion, 5)
	cursed.Bless = 2
	s.HandleWarehouseOp(sess, dwords(cursed.ObjectID, 5), opDeposit, 1, p)
	if rows := stored(t, deps, "甲", handler.WhTypePersonal)[itemPotion]; len(rows) != 1 || rows[0] != 10 {
		t.Fatalf("應併成一堆: %v", rows)
	}
}
