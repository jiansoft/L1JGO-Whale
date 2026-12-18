package system

import (
	"testing"

	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 武器屬性強化卷軸、象牙塔卷軸照 Java 各自的流程；一般卷軸不能強化象牙塔裝備。
func TestSpecialEnchantScrolls(t *testing.T) {
	deps := newFlowDeps(t)
	engine, err := scripting.NewEngine("../../scripts", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(engine.Close)
	deps.Scripting = engine
	s := &ItemUseSystem{deps: deps}
	p, _ := newFlowPlayer(t, deps, 1, "甲")
	use := func(scrollID int32, target *world.InvItem) *world.InvItem {
		t.Helper()
		sc := p.Inv.FindByItemID(scrollID)
		if sc == nil {
			sc = give(t, deps, p, scrollID, 5)
		}
		s.EnchantItem(p.Session, dwords(target.ObjectID), p, sc, deps.Items.Get(scrollID))
		return sc
	}

	// 屬性卷軸：必定成功時，同屬性 +1 到 3 為止，換屬性從 1 開始
	dagger := give(t, deps, p, itemDagger, 1)
	deps.Config.Enchant.AttrChance = 1
	wind := use(41429, dagger)
	if dagger.AttrEnchantKind != 8 || dagger.AttrEnchantLevel != 1 || wind.Count != 4 {
		t.Fatalf("風屬性 %d/%d 卷軸=%d", dagger.AttrEnchantKind, dagger.AttrEnchantLevel, wind.Count)
	}
	use(41429, dagger)
	use(41429, dagger)
	use(41429, dagger) // 已達 3，不扣卷軸
	if dagger.AttrEnchantLevel != 3 || wind.Count != 2 {
		t.Fatalf("上限 3：等級=%d 卷軸=%d", dagger.AttrEnchantLevel, wind.Count)
	}
	use(41432, dagger)
	if dagger.AttrEnchantKind != 2 || dagger.AttrEnchantLevel != 1 {
		t.Fatalf("換火屬性 %d/%d", dagger.AttrEnchantKind, dagger.AttrEnchantLevel)
	}
	// 失敗只扣卷軸
	deps.Config.Enchant.AttrChance = 0
	earth := use(41430, dagger)
	if dagger.AttrEnchantKind != 2 || earth.Count != 4 {
		t.Fatal("失敗時屬性不變、仍扣卷軸")
	}
	// 用在防具上沒有效果
	helm := give(t, deps, p, 21051, 1)
	if use(41430, helm); earth.Count != 4 || helm.AttrEnchantKind != 0 {
		t.Fatal("屬性卷軸不能用在防具")
	}

	// 象牙塔卷軸：只能用在象牙塔裝備，安定值以下必定 +1
	ivory := give(t, deps, p, 7, 1)
	tower := use(ivoryTowerWeaponScroll, dagger)
	if dagger.EnchantLvl != 0 || tower.Count != 5 {
		t.Fatal("象牙塔卷軸不能用在一般武器")
	}
	use(ivoryTowerWeaponScroll, ivory)
	if ivory.EnchantLvl != 1 || tower.Count != 4 {
		t.Fatalf("象牙塔短劍 +%d 卷軸=%d", ivory.EnchantLvl, tower.Count)
	}
	ivory.EnchantLvl = int8(deps.Items.Get(7).SafeEnchant)
	use(ivoryTowerWeaponScroll, ivory)
	if tower.Count != 4 {
		t.Fatal("到安定值後沒有效果，不扣卷軸")
	}
	armorScroll := use(ivoryTowerArmorScroll, helm)
	if helm.EnchantLvl != 1 || armorScroll.Count != 4 {
		t.Fatalf("象牙塔防具 +%d", helm.EnchantLvl)
	}
	// 一般卷軸不能強化象牙塔裝備
	normal := use(scrollWeapon, ivory)
	if normal.Count != 5 {
		t.Fatal("一般卷軸不可強化象牙塔武器")
	}
	// 安定值為負的武器不能屬性強化
	info := deps.Items.Get(itemDagger)
	orig := info.SafeEnchant
	info.SafeEnchant = -1
	defer func() { info.SafeEnchant = orig }()
	if use(41430, dagger); earth.Count != 4 {
		t.Fatal("不可強化的武器不扣屬性卷軸")
	}
}
