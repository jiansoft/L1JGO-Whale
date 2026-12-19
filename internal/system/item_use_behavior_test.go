package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func newConsumableSystem(t *testing.T) (*ItemUseSystem, *handler.Deps, *world.PlayerInfo) {
	t.Helper()
	deps := newFlowDeps(t)
	engine, err := scripting.NewEngine("../../scripts", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(engine.Close)
	deps.Scripting = engine
	deps.Config.Gameplay.MaxFoodSatiety = 225
	p, _ := newFlowPlayer(t, deps, 1, "甲")
	p.MaxHP, p.HP, p.MaxMP, p.MP = 100, 50, 100, 20
	return &ItemUseSystem{deps: deps}, deps, p
}

func TestManaPotionRestoresMPUpToMaximum(t *testing.T) {
	s, deps, p := newConsumableSystem(t)
	potion := give(t, deps, p, 40042, 3) // 固定回復 50
	if !s.UseConsumable(p.Session, p, potion, deps.Items.Get(40042)) || p.MP != 70 || potion.Count != 2 {
		t.Fatalf("MP=%d 數量=%d，應回復 50 並扣一瓶", p.MP, potion.Count)
	}
	p.MP = 80
	s.UseConsumable(p.Session, p, potion, deps.Items.Get(40042))
	if p.MP != 100 {
		t.Fatalf("MP 不可超過上限：%d", p.MP)
	}
	// 魔力已滿仍然消耗（Java 行為）
	s.UseConsumable(p.Session, p, potion, deps.Items.Get(40042))
	if p.MP != 100 || p.Inv.FindByItemID(40042) != nil {
		t.Fatalf("已滿時仍要消耗藥水：MP=%d", p.MP)
	}
}

func TestCurePoisonPotionClearsPoison(t *testing.T) {
	s, deps, p := newConsumableSystem(t)
	p.PoisonType = 1
	potion := give(t, deps, p, 40017, 1)
	if !s.UseConsumable(p.Session, p, potion, deps.Items.Get(40017)) {
		t.Fatal("解毒藥水應消耗")
	}
	if p.PoisonType != 0 {
		t.Fatalf("中毒狀態沒有解除：%d", p.PoisonType)
	}
}

func TestFoodRaisesSatietyAndStopsAtMaximum(t *testing.T) {
	s, deps, p := newConsumableSystem(t)
	meat := give(t, deps, p, 40056, 5) // food_volume 100 → +10
	p.Food = 100
	s.UseConsumable(p.Session, p, meat, deps.Items.Get(40056))
	if p.Food != 110 || !p.Dirty {
		t.Fatalf("飽食度 %d，應為 110", p.Food)
	}
	p.Food = 220
	s.UseConsumable(p.Session, p, meat, deps.Items.Get(40056))
	if p.Food != 225 || p.FoodFullTime == 0 {
		t.Fatalf("飽食度達上限 %d，應記錄生存吶喊計時", p.Food)
	}
	before := meat.Count
	s.UseConsumable(p.Session, p, meat, deps.Items.Get(40056))
	if p.Food != 225 || meat.Count != before-1 {
		t.Fatalf("已滿仍會吃掉食物但飽食度不變：%d", p.Food)
	}

	// 食物量不足 10 時，Java 一律加 5
	info := *deps.Items.Get(40056)
	info.FoodVolume = 7
	p.Food = 10
	s.UseConsumable(p.Session, p, meat, &info)
	if p.Food != 15 {
		t.Fatalf("食物量不足 10 應加 5：%d", p.Food)
	}
}

func TestDecayPotionBlocksDrinkingPotions(t *testing.T) {
	s, deps, p := newConsumableSystem(t)
	p.AddBuff(&world.ActiveBuff{SkillID: handler.SkillDecayPotion, TicksLeft: 60})
	potion := give(t, deps, p, 40010, 1)
	if s.UseConsumable(p.Session, p, potion, deps.Items.Get(40010)) || p.HP != 50 || potion.Count != 1 {
		t.Fatal("藥水腐敗期間不可喝藥水")
	}
}
