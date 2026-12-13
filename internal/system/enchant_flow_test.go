package system

import (
	"testing"

	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

const (
	scrollArmor  int32 = 40074
	scrollWeapon int32 = 40087
)

func TestEnchantScrollOutcomes(t *testing.T) {
	deps := newFlowDeps(t)
	engine, err := scripting.NewEngine("../../scripts", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(engine.Close)
	deps.Scripting = engine
	// 機率設為負值，讓超過安定值的衝裝必定碎裂，結果可預期
	deps.Config.Enchant.WeaponChance, deps.Config.Enchant.ArmorChance = -1, -1
	s := &ItemUseSystem{deps: deps}
	p, _ := newFlowPlayer(t, deps, 1, "甲")
	dagger := give(t, deps, p, itemDagger, 1)
	safe := int8(deps.Items.Get(itemDagger).SafeEnchant)

	use := func(scrollID int32, scrollBless byte, target int32) {
		t.Helper()
		sc := p.Inv.FindByItemID(scrollID)
		if sc == nil {
			sc = give(t, deps, p, scrollID, 1)
		}
		sc.Bless = scrollBless
		s.EnchantItem(p.Session, dwords(target), p, sc, deps.Items.Get(scrollID))
	}

	scrolls := give(t, deps, p, scrollWeapon, 3)
	use(scrollWeapon, 1, dagger.ObjectID)
	if dagger.EnchantLvl != 1 || scrolls.Count != 2 {
		t.Fatalf("安定值內必定成功並消耗一張 強化=%d 卷軸=%d", dagger.EnchantLvl, scrolls.Count)
	}
	// 不合法的目標不消耗卷軸
	dagger.Bless = 129
	use(scrollWeapon, 1, dagger.ObjectID)
	dagger.Bless = 1
	use(scrollWeapon, 1, 999999)
	use(scrollArmor, 1, dagger.ObjectID) // 防具卷軸不能衝武器
	if dagger.EnchantLvl != 1 || scrolls.Count != 2 || total(p, scrollArmor) != 1 {
		t.Fatalf("強化=%d 卷軸=%d", dagger.EnchantLvl, scrolls.Count)
	}
	use(scrollWeapon, 2, dagger.ObjectID) // 詛咒卷軸降 1
	if dagger.EnchantLvl != 0 {
		t.Fatalf("詛咒卷軸 強化=%d", dagger.EnchantLvl)
	}

	dagger.EnchantLvl = safe
	use(scrollWeapon, 1, dagger.ObjectID)
	if p.Inv.FindByObjectID(dagger.ObjectID) != nil {
		t.Fatal("超過安定值失敗應碎裂")
	}
	cursed := give(t, deps, p, itemDagger, 1)
	cursed.EnchantLvl = -7
	use(scrollWeapon, 2, cursed.ObjectID)
	if total(p, itemDagger) != 0 {
		t.Fatal("詛咒到 -7 再衝應碎裂")
	}
	if got := total(p, world.AdenaItemID); got != 0 {
		t.Fatalf("衝裝不應產生金幣 %d", got)
	}
}
