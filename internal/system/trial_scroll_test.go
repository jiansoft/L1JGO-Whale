package system

import (
	"testing"

	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 試煉卷軸任務可以重複拿，只能用在試煉之劍，試煉之劍也只能用它。
func TestTrialScrollOnlyFitsTrialSwords(t *testing.T) {
	deps := newFlowDeps(t)
	deps.Scripting = scripting.NewEngine(zap.NewNop())
	s := &ItemUseSystem{deps: deps}
	p, _ := newFlowPlayer(t, deps, 1, "甲")
	dagger, trial := give(t, deps, p, itemDagger, 1), give(t, deps, p, 246, 1)
	trialScroll, normal := give(t, deps, p, trialWeaponScroll, 5), give(t, deps, p, scrollWeapon, 5)
	for _, c := range []struct {
		name           string
		scroll, target *world.InvItem
		works          bool
	}{
		{"試煉卷軸不能強化別的武器", trialScroll, dagger, false},
		{"一般卷軸不能強化試煉之劍", normal, trial, false},
		{"試煉卷軸強化試煉之劍", trialScroll, trial, true},
		{"一般卷軸強化一般武器", normal, dagger, true},
	} {
		count, level := c.scroll.Count, c.target.EnchantLvl
		s.EnchantItem(p.Session, dwords(c.target.ObjectID), p, c.scroll, deps.Items.Get(c.scroll.ItemID))
		if used, up := c.scroll.Count < count, c.target.EnchantLvl > level; used != c.works || up != c.works {
			t.Errorf("%s：用掉卷軸=%v 強化=%v", c.name, used, up)
		}
	}
}

func TestDestroyArmorScroll(t *testing.T) {
	deps := newFlowDeps(t)
	s := &ItemUseSystem{deps: deps}
	p, _ := newFlowPlayer(t, deps, 1, "甲")
	helm, dagger, scrolls := give(t, deps, p, 20011, 1), give(t, deps, p, itemDagger, 1), give(t, deps, p, destroyArmorScroll, 3)
	use := func(target *world.InvItem) {
		s.EnchantItem(p.Session, dwords(target.ObjectID), p, scrolls, deps.Items.Get(destroyArmorScroll))
	}
	helm.Equipped = true
	p.Equip.Set(world.SlotHelm, helm)
	use(helm)
	if p.Inv.FindByObjectID(helm.ObjectID) != nil || helm.EnchantLvl != 0 || scrolls.Count != 2 {
		t.Errorf("頭盔應該毀掉、用掉一張卷軸：強化=%d 卷軸=%d", helm.EnchantLvl, scrolls.Count)
	}
	use(dagger)
	if p.Inv.FindByObjectID(dagger.ObjectID) == nil || dagger.EnchantLvl != 0 || scrolls.Count != 1 {
		t.Errorf("對武器用只有卷軸會消失：卷軸=%d", scrolls.Count)
	}
}
