package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

func newTradeFlow(t *testing.T) (s *TradeSystem, deps *handler.Deps, a, b *world.PlayerInfo) {
	t.Helper()
	deps = newFlowDeps(t)
	s = NewTradeSystem(deps)
	a, _ = newFlowPlayer(t, deps, 1, "甲")
	b, _ = newFlowPlayer(t, deps, 2, "乙")
	return
}

func openTrade(s *TradeSystem, a, b *world.PlayerInfo) {
	s.InitiateTrade(a.Session, a, b)
	s.HandleYesNo(b.Session, b, b.TradePartnerID, true)
}

// both 回傳兩人背包中某道具的總和，用來檢查道具有沒有憑空消失或增加。
func both(a, b *world.PlayerInfo, itemID int32) int32 { return total(a, itemID) + total(b, itemID) }

func TestTradeExchangesItemsAndGold(t *testing.T) {
	s, deps, a, b := newTradeFlow(t)
	give(t, deps, a, world.AdenaItemID, 1000)
	dagger := give(t, deps, a, itemDagger, 1)
	dagger.EnchantLvl = 9
	potion := give(t, deps, b, itemPotion, 40)
	give(t, deps, b, world.AdenaItemID, 5)
	openTrade(s, a, b)

	s.AddItem(a.Session, a, dagger.ObjectID, 1)
	s.AddItem(a.Session, a, 0, 300)
	s.AddItem(b.Session, b, potion.ObjectID, 15)
	s.Accept(a.Session, a)
	if total(a, itemPotion) != 0 {
		t.Fatal("只有一方確認不可成交")
	}
	s.Accept(b.Session, b)

	if total(b, itemDagger) != 1 || total(a, itemPotion) != 15 || total(b, itemPotion) != 25 ||
		total(a, world.AdenaItemID) != 700 || total(b, world.AdenaItemID) != 305 {
		t.Fatalf("成交後 甲:藥水=%d 金=%d 乙:匕首=%d 藥水=%d 金=%d",
			total(a, itemPotion), total(a, world.AdenaItemID), total(b, itemDagger), total(b, itemPotion), total(b, world.AdenaItemID))
	}
	if got := b.Inv.FindByItemID(itemDagger); got.EnchantLvl != 9 || got.ObjectID != dagger.ObjectID {
		t.Fatalf("匕首要保留強化值與物件編號: %+v", got)
	}
	if a.TradePartnerID != 0 || b.TradePartnerID != 0 || a.TradeItems != nil || b.TradeGold != 0 {
		t.Fatal("成交後應清除交易狀態")
	}
}

func TestTradeCancelReturnsEverything(t *testing.T) {
	s, deps, a, b := newTradeFlow(t)
	give(t, deps, a, world.AdenaItemID, 500)
	dagger := give(t, deps, a, itemDagger, 1)
	dagger.EnchantLvl = 5
	potion := give(t, deps, b, itemPotion, 10)
	openTrade(s, a, b)
	s.AddItem(a.Session, a, dagger.ObjectID, 0) // 0 代表整疊
	s.AddItem(a.Session, a, 0, 200)
	s.AddItem(b.Session, b, potion.ObjectID, 999)
	if total(a, itemDagger) != 0 || total(a, world.AdenaItemID) != 300 || total(b, itemPotion) != 0 {
		t.Fatal("放入交易窗後應立即從背包扣除")
	}
	s.Cancel(b)
	if total(a, itemDagger) != 1 || total(a, world.AdenaItemID) != 500 || total(b, itemPotion) != 10 {
		t.Fatalf("取消後 匕首=%d 金=%d 藥水=%d", total(a, itemDagger), total(a, world.AdenaItemID), total(b, itemPotion))
	}
	if a.Inv.FindByItemID(itemDagger).EnchantLvl != 5 {
		t.Fatal("退回的道具要保留強化值")
	}
}

// 對方改內容時要重置確認，否則可以在對方按下確認後偷換道具。
func TestTradeChangeResetsConfirmation(t *testing.T) {
	s, deps, a, b := newTradeFlow(t)
	dagger := give(t, deps, a, itemDagger, 1)
	potion := give(t, deps, b, itemPotion, 10)
	openTrade(s, a, b)
	s.AddItem(a.Session, a, dagger.ObjectID, 1)
	s.Accept(b.Session, b)
	s.AddItem(a.Session, a, potion.ObjectID, 1) // 不屬於甲
	s.Accept(a.Session, a)
	if total(b, itemDagger) != 0 || b.TradeOk {
		t.Fatal("甲變更交易內容後，乙先前的確認應失效")
	}
}

func TestTradeRejectsAndLimits(t *testing.T) {
	s, deps, a, b := newTradeFlow(t)
	c, _ := newFlowPlayer(t, deps, 3, "丙")
	equipped := give(t, deps, a, itemDagger, 1)
	equipped.Equipped = true

	s.AddItem(a.Session, a, equipped.ObjectID, 1) // 尚未交易
	s.Accept(a.Session, a)
	s.CancelIfActive(a)
	s.InitiateTrade(a.Session, a, b)
	s.InitiateTrade(c.Session, c, b) // 對方忙碌
	if c.TradePartnerID != 0 || b.TradePartnerID != a.CharID {
		t.Fatal("交易中的對象不可再被邀請")
	}
	s.HandleYesNo(b.Session, b, a.CharID, false)
	if a.TradePartnerID != 0 || b.TradePartnerID != 0 {
		t.Fatal("拒絕後雙方應清除狀態")
	}
	s.HandleYesNo(b.Session, b, 999, true) // 邀請方已不在
	if b.TradeWindowOpen {
		t.Fatal("邀請方不存在時不可開啟視窗")
	}

	openTrade(s, a, b)
	s.AddItem(a.Session, a, equipped.ObjectID, 1)
	s.AddItem(a.Session, a, 0, 50) // 沒有金幣
	s.AddItem(a.Session, a, 0, -5)
	if total(a, itemDagger) != 1 || a.TradeGold != 0 || len(a.TradeItems) != 0 {
		t.Fatal("裝備中的道具與沒有的金幣不可放入")
	}
	for range 20 {
		s.AddItem(a.Session, a, give(t, deps, a, itemDagger, 1).ObjectID, 1)
	}
	if len(a.TradeItems) != 16 || total(a, itemDagger) != 5 {
		t.Fatalf("上限 16 件 got=%d 背包=%d", len(a.TradeItems), total(a, itemDagger))
	}
}

func TestTradePartnerGoneReturnsItems(t *testing.T) {
	for name, act := range map[string]func(*TradeSystem, *world.PlayerInfo){
		"加道具": func(s *TradeSystem, a *world.PlayerInfo) { s.AddItem(a.Session, a, 0, 1) },
		"確認":  func(s *TradeSystem, a *world.PlayerInfo) { s.Accept(a.Session, a) },
		"取消":  func(s *TradeSystem, a *world.PlayerInfo) { s.CancelIfActive(a) },
	} {
		t.Run(name, func(t *testing.T) {
			s, deps, a, b := newTradeFlow(t)
			potion := give(t, deps, a, itemPotion, 10)
			openTrade(s, a, b)
			s.AddItem(a.Session, a, potion.ObjectID, 10)
			deps.World.RemovePlayer(b.SessionID)
			act(s, a)
			if total(a, itemPotion) != 10 || a.TradePartnerID != 0 {
				t.Fatalf("對方離線後應退回 藥水=%d", total(a, itemPotion))
			}
		})
	}
}

func TestTradeDisconnectRestoresDeductedItems(t *testing.T) {
	s, deps, a, b := newTradeFlow(t)
	give(t, deps, a, world.AdenaItemID, 100)
	potion := give(t, deps, a, itemPotion, 10)
	openTrade(s, a, b)
	s.AddItem(a.Session, a, potion.ObjectID, 4)
	s.AddItem(a.Session, a, 0, 100)
	restoreTradeItemsOnDisconnect(a)
	if total(a, itemPotion) != 10 || total(a, world.AdenaItemID) != 100 {
		t.Fatalf("斷線存檔前要補回 藥水=%d 金=%d", total(a, itemPotion), total(a, world.AdenaItemID))
	}
}

// 回歸測試。

func TestTradeChangingGoldAmountKeepsGold(t *testing.T) {
	s, deps, a, b := newTradeFlow(t)
	give(t, deps, a, world.AdenaItemID, 1000)
	openTrade(s, a, b)
	s.AddItem(a.Session, a, 0, 1000)
	s.AddItem(a.Session, a, 0, 500)
	s.Cancel(a)
	if got := both(a, b, world.AdenaItemID); got != 1000 {
		t.Fatalf("取消後金幣總數=%d，應為 1000", got)
	}
}

// 對方拿不動或沒有空格時不能放進視窗；改金額被拒絕時，原本的金額不變。
func TestTradeRejectsWhatPartnerCannotCarry(t *testing.T) {
	s, deps, a, b := newTradeFlow(t)
	give(t, deps, a, world.AdenaItemID, 1000)
	heavy := give(t, deps, a, itemDagger, 1)
	openTrade(s, a, b)
	s.AddItem(a.Session, a, 0, 100)
	load := b.Inv.AddItem(99999998, 1, "重物", 0, world.PlayerMaxWeight(b)*1000, false, 1)
	drainSkillTestPackets(a.Session)
	drainSkillTestPackets(b.Session)
	s.AddItem(a.Session, a, heavy.ObjectID, 1)
	if len(a.TradeItems) != 0 || total(a, itemDagger) != 1 {
		t.Fatal("對方太重時不可放入")
	}
	if !hasServerMessage(drainSkillTestPackets(a.Session), 271) || !hasServerMessage(drainSkillTestPackets(b.Session), 270) {
		t.Fatal("雙方都要收到太重的訊息")
	}
	if deps.Items.Get(world.AdenaItemID).Weight > 0 {
		s.AddItem(a.Session, a, 0, 1000)
		if a.TradeGold != 100 {
			t.Fatalf("被拒絕時視窗上的金額不變，得到 %d", a.TradeGold)
		}
	}

	b.Inv.RemoveItem(load.ObjectID, 1)
	for b.Inv.Size() < world.MaxInventorySize {
		b.Inv.AddItem(99999998, 1, "佔位", 0, 0, false, 1)
	}
	s.AddItem(a.Session, a, heavy.ObjectID, 1)
	if len(a.TradeItems) != 0 {
		t.Fatal("對方沒有空格時不可放入")
	}
}

func TestTradeRejectsSealedItem(t *testing.T) {
	s, deps, a, b := newTradeFlow(t)
	dagger := give(t, deps, a, itemDagger, 1)
	dagger.Bless = 129
	openTrade(s, a, b)
	s.AddItem(a.Session, a, dagger.ObjectID, 1)
	if len(a.TradeItems) != 0 {
		t.Fatal("封印道具不可放入交易")
	}
}

// 丟在地上再由別人撿走等同交易，限制要一致。
func TestDropRejectsSealedAndUntradeableItems(t *testing.T) {
	deps := newFlowDeps(t)
	s := NewItemGroundSystem(deps)
	p, _ := newFlowPlayer(t, deps, 1, "甲")
	sealed := give(t, deps, p, itemDagger, 1)
	sealed.Bless = 129
	bound := give(t, deps, p, itemDagger, 1)

	s.DropItem(p.Session, p, sealed.ObjectID, 1)
	original := deps.Items.Get(itemDagger).Tradeable
	deps.Items.Get(itemDagger).Tradeable = false
	s.DropItem(p.Session, p, bound.ObjectID, 1)
	deps.Items.Get(itemDagger).Tradeable = original

	if total(p, itemDagger) != 2 || len(deps.World.GetNearbyGroundItems(p.X, p.Y, p.MapID)) != 0 {
		t.Fatalf("不可丟棄 背包=%d", total(p, itemDagger))
	}
}
