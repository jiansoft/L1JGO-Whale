package system

import "testing"

// 商店賣的一般強化卷軸一次只加 1；祝福卷軸才有機會一次加 2 或 3。
func TestPlainScrollAddsOneLevel(t *testing.T) {
	d := newDuel(t)
	const blessedWeaponScroll int32 = 140087
	items := &ItemUseSystem{deps: d.deps}
	best := func(scrollID int32) (most int8) {
		for range 60 {
			dagger := give(t, d.deps, d.caster, itemDagger, 1)
			dagger.EnchantLvl = 0
			scroll := give(t, d.deps, d.caster, scrollID, 1)
			scroll.Bless = byte(d.deps.Items.Get(scrollID).Bless)
			items.EnchantItem(d.caster.Session, dwords(dagger.ObjectID), d.caster, scroll, d.deps.Items.Get(scrollID))
			most = max(most, dagger.EnchantLvl)
			d.caster.Inv.RemoveItem(dagger.ObjectID, 1)
			d.drain()
		}
		return most
	}
	if got := best(scrollWeapon); got != 1 {
		t.Errorf("一般卷軸一次加 %d", got)
	}
	if got := best(blessedWeaponScroll); got != 3 {
		t.Errorf("祝福卷軸 60 次裡最多加 %d，應有加 3 的", got)
	}
}
