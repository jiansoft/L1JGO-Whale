package system

import (
	"testing"

	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

const (
	accGrade0 int32 = 20250 // 變形怪首領項鍊（上等）
	accGrade1 int32 = 20254 // 魅力項鍊（中等）
	accGrade2 int32 = 20244 // 小型魅力項鍊（初等）
)

func TestAccessoryEnchantChanceMatchesJava(t *testing.T) {
	// Java: (50 + lv) / (lv + 1) + 35（整數除法）
	for lv, want := range map[int]int{0: 85, 1: 60, 2: 52, 5: 44, 9: 40} {
		if got := accessoryEnchantChance(lv); got != want {
			t.Errorf("+%d 成功率 %d，要 %d", lv, got, want)
		}
	}
}

func TestAccessoryEnchantScroll(t *testing.T) {
	deps := newFlowDeps(t)
	s := &ItemUseSystem{deps: deps}
	p, _ := newFlowPlayer(t, deps, 1, "甲")
	orig := accessoryRoll
	defer func() { accessoryRoll = orig }()
	use := func(target *world.InvItem) *world.InvItem {
		t.Helper()
		sc := p.Inv.FindByItemID(accessoryEnchantScroll)
		if sc == nil {
			sc = give(t, deps, p, accessoryEnchantScroll, 40)
		}
		s.EnchantItem(p.Session, dwords(target.ObjectID), p, sc, deps.Items.Get(accessoryEnchantScroll))
		return sc
	}
	accessoryRoll = func() int { return 1 } // 必定成功

	// 上等：四屬性 +1；+5 升 +6 時 HPR/MPR 各 +1
	a := give(t, deps, p, accGrade0, 1)
	sc := use(a)
	if a.EnchantLvl != 1 || a.Acc.EarthMR != 1 || a.Acc.FireMR != 1 || a.Acc.WaterMR != 1 || a.Acc.WindMR != 1 || sc.Count != 39 {
		t.Fatalf("上等 +1：%+v lv=%d 卷軸=%d", a.Acc, a.EnchantLvl, sc.Count)
	}
	for range 4 {
		use(a)
	}
	if a.Acc.HPR != 0 {
		t.Fatal("+5 前沒有額外獎勵")
	}
	use(a) // +5 → +6
	if a.EnchantLvl != 6 || a.Acc.HPR != 1 || a.Acc.MPR != 1 || a.Acc.EarthMR != 6 {
		t.Fatalf("上等 +6：%+v", a.Acc)
	}

	// 中等：HP +2，+6 魔防 +1；初等：MP +1，+6 魔攻 +1
	b := give(t, deps, p, accGrade1, 1)
	c := give(t, deps, p, accGrade2, 1)
	for range 6 {
		use(b)
		use(c)
	}
	if b.Acc.HP != 12 || b.Acc.MDef != 1 || c.Acc.MP != 6 || c.Acc.SP != 1 {
		t.Fatalf("中等 %+v 初等 %+v", b.Acc, c.Acc)
	}

	// 上限 +10：到 +10 後不再有效果、不扣卷軸
	for range 4 {
		use(a)
	}
	before := p.Inv.FindByItemID(accessoryEnchantScroll).Count
	use(a)
	if a.EnchantLvl != 10 || p.Inv.FindByItemID(accessoryEnchantScroll).Count != before {
		t.Fatalf("上限 +10：lv=%d", a.EnchantLvl)
	}

	// 不是飾品、沒有等級的飾品：沒有效果
	dagger := give(t, deps, p, itemDagger, 1)
	use(dagger)
	if dagger.EnchantLvl != 0 || p.Inv.FindByItemID(accessoryEnchantScroll).Count != before {
		t.Fatal("武器不能用飾品卷軸")
	}

	// 失敗：飾品消失、扣一張卷軸
	accessoryRoll = func() int { return 100 }
	d := give(t, deps, p, accGrade0, 1)
	use(d)
	if p.Inv.FindByObjectID(d.ObjectID) != nil || p.Inv.FindByItemID(accessoryEnchantScroll).Count != before-1 {
		t.Fatal("失敗時飾品消失並扣卷軸")
	}
}

// 裝備中的飾品強化後，加成要算進角色能力；脫下後要還原。
func TestAccessoryBonusAppliesToEquipStats(t *testing.T) {
	deps := newFlowDeps(t)
	p, _ := newFlowPlayer(t, deps, 1, "甲")
	amulet := give(t, deps, p, accGrade1, 1)
	amulet.Equipped = true
	p.Equip.Set(world.SlotAmulet, amulet)

	base := calcEquipStats(p, deps.Items, nil, nil)
	amulet.Acc = world.AccessoryBonus{FireMR: 3, HPR: 1, MPR: 2, HP: 4, MP: 5, MDef: 6, SP: 7, EarthMR: 1, WaterMR: 1, WindMR: 1}
	got := calcEquipStats(p, deps.Items, nil, nil)
	if got.DefFire-base.DefFire != 3 || got.AddHP-base.AddHP != 4 || got.AddMP-base.AddMP != 5 || got.MDef-base.MDef != 6 ||
		got.AddSP-base.AddSP != 7 || got.AddHPR-base.AddHPR != 1 || got.AddMPR-base.AddMPR != 2 ||
		got.DefEarth-base.DefEarth != 1 || got.DefWater-base.DefWater != 1 || got.DefWind-base.DefWind != 1 {
		t.Fatalf("加成未計入：%+v vs %+v", got, base)
	}
}

func TestAccessoryBonusSliceRoundTrip(t *testing.T) {
	if (world.AccessoryBonus{}).Slice() != nil || !world.AccessoryBonusFrom(nil).IsZero() || !world.AccessoryBonusFrom([]int16{1, 2}).IsZero() {
		t.Fatal("沒有加成或資料長度不符視為沒有加成")
	}
	b := world.AccessoryBonus{EarthMR: 1, FireMR: 2, WaterMR: 3, WindMR: 4, HPR: 5, MPR: 6, HP: 7, MP: 8, MDef: 9, SP: 10}
	if world.AccessoryBonusFrom(b.Slice()) != b {
		t.Fatal("轉換後要相同")
	}
}

// 存進倉庫再領出來，飾品加成不可遺失。
func TestAccessoryBonusSurvivesWarehouseRoundTrip(t *testing.T) {
	bonus := world.AccessoryBonus{FireMR: 2, HP: 4, SP: 1}
	item := &world.InvItem{ObjectID: 5, ItemID: accGrade0, Count: 1, Acc: bonus}
	row := warehouseItemFromInvItem("a", "b", 3, item, 1)
	if got := world.AccessoryBonusFrom(row.AccBonus); got != bonus {
		t.Fatalf("存入倉庫 %+v", got)
	}
	cache := warehouseCacheFromPersistItem(row, nil)
	if cache.Acc != bonus {
		t.Fatalf("倉庫快取 %+v", cache.Acc)
	}
	back := &world.InvItem{}
	copyWarehouseCacheState(back, cache)
	if back.Acc != bonus {
		t.Fatalf("領出 %+v", back.Acc)
	}
}

// 裝備中的飾品：強化成功要重算能力，失敗則先脫下再消失。
func TestAccessoryEnchantWhileEquipped(t *testing.T) {
	deps := newFlowDeps(t)
	deps.Equip = NewEquipSystem(deps)
	s := &ItemUseSystem{deps: deps}
	p, _ := newFlowPlayer(t, deps, 1, "甲")
	orig := accessoryRoll
	defer func() { accessoryRoll = orig }()
	use := func(target *world.InvItem) {
		t.Helper()
		sc := p.Inv.FindByItemID(accessoryEnchantScroll)
		if sc == nil {
			sc = give(t, deps, p, accessoryEnchantScroll, 10)
		}
		s.EnchantItem(p.Session, dwords(target.ObjectID), p, sc, deps.Items.Get(accessoryEnchantScroll))
	}

	base := p.MaxHP
	amulet := give(t, deps, p, accGrade1, 1)
	amulet.Equipped = true
	p.Equip.Set(world.SlotAmulet, amulet)
	deps.Equip.RecalcEquipStats(p.Session, p)
	hp := p.MaxHP
	accessoryRoll = func() int { return 1 }
	use(amulet)
	if p.MaxHP != hp+2 {
		t.Fatalf("裝備中強化成功 MaxHP %d → %d，應 +2", hp, p.MaxHP)
	}

	accessoryRoll = func() int { return 100 }
	use(amulet)
	if p.Inv.FindByObjectID(amulet.ObjectID) != nil || p.Equip.Get(world.SlotAmulet) != nil || p.MaxHP != base {
		t.Fatalf("失敗要脫下並消失，MaxHP=%d", p.MaxHP)
	}

	// 資料裡的飾品等級超出範圍：沒有效果、不扣卷軸
	bad := give(t, deps, p, accGrade2, 1)
	info := deps.Items.Get(accGrade2)
	info.Grade = 9
	defer func() { info.Grade = 2 }()
	count := p.Inv.FindByItemID(accessoryEnchantScroll).Count
	use(bad)
	if bad.EnchantLvl != 0 || p.Inv.FindByItemID(accessoryEnchantScroll).Count != count {
		t.Fatal("等級超出範圍不可強化")
	}
}

// 屬性卷軸、象牙塔卷軸用在裝備中的道具時，也要重算能力。
func TestSpecialEnchantRecalcsEquippedItems(t *testing.T) {
	deps := newFlowDeps(t)
	deps.Equip = NewEquipSystem(deps)
	engine, err := scripting.NewEngine("../../scripts", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(engine.Close)
	deps.Scripting = engine
	deps.Config.Enchant.AttrChance = 1
	s := &ItemUseSystem{deps: deps}
	p, _ := newFlowPlayer(t, deps, 1, "甲")
	dagger := give(t, deps, p, itemDagger, 1)
	dagger.Equipped = true
	p.Equip.Set(world.SlotWeapon, dagger)
	helm := give(t, deps, p, 21051, 1)
	helm.Equipped = true
	p.Equip.Set(world.SlotHelm, helm)
	for _, c := range []struct {
		scroll int32
		target *world.InvItem
	}{{41429, dagger}, {ivoryTowerArmorScroll, helm}} {
		sc := give(t, deps, p, c.scroll, 1)
		s.EnchantItem(p.Session, dwords(c.target.ObjectID), p, sc, deps.Items.Get(c.scroll))
	}
	if dagger.AttrEnchantLevel != 1 || helm.EnchantLvl != 1 {
		t.Fatalf("屬性 %d 象牙塔 %d", dagger.AttrEnchantLevel, helm.EnchantLvl)
	}
}

func TestAccessoryRollInRange(t *testing.T) {
	for range 200 {
		if r := accessoryRoll(); r < 1 || r > 100 {
			t.Fatalf("骰子 %d 超出 1~100", r)
		}
	}
}
