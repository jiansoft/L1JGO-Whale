package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// findWearable 找一件王族可穿、沒有等級限制、指定類型的道具。
func findWearable(t *testing.T, items *data.ItemTable, typ string, skip ...int32) *data.ItemInfo {
	t.Helper()
next:
	for id := int32(1); id < 500000; id++ {
		info := items.Get(id)
		if info == nil || info.Type != typ || !info.UseRoyal || info.MinLevel > 0 || info.MaxLevel > 0 || info.Bless == 2 {
			continue
		}
		for _, s := range skip {
			if s == id {
				continue next
			}
		}
		return info
	}
	t.Fatalf("找不到類型 %s 的道具", typ)
	return nil
}

// 穿脫順序：T 恤在盔甲、斗篷之下；盾牌與臂甲互斥；雙手武器會被盾牌卸下；戒指依序填欄位。
func TestArmorLayeringAndSlots(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	resetPlayer(p, 0)
	p.Level = 90
	eq := w.deps.Equip.(*EquipSystem)
	item := func(info *data.ItemInfo) *world.InvItem {
		it := give(t, w.deps, p, info.ItemID, 1)
		it.Bless = 1
		return it
	}
	wear := func(it *world.InvItem) {
		eq.EquipArmor(p.Session, p, it, w.deps.Items.Get(it.ItemID))
		w.drain()
	}
	on := func(slot world.EquipSlot, it *world.InvItem) bool {
		got := p.Equip.Get(slot)
		return got != nil && got.ObjectID == it.ObjectID
	}

	shirt := item(findWearable(t, w.deps.Items, "T"))
	armor := item(findWearable(t, w.deps.Items, "armor"))
	cloak := item(findWearable(t, w.deps.Items, "cloak"))

	wear(cloak)
	wear(armor)
	wear(shirt)
	if on(world.SlotArmor, armor) || on(world.SlotTShirt, shirt) {
		t.Fatal("穿著斗篷時不能再穿盔甲或 T 恤")
	}
	wear(cloak) // 脫斗篷
	wear(armor)
	wear(shirt)
	if !on(world.SlotArmor, armor) || on(world.SlotTShirt, shirt) {
		t.Fatal("穿著盔甲時不能穿 T 恤")
	}
	wear(armor)
	wear(shirt)
	wear(armor)
	wear(cloak)
	if !on(world.SlotTShirt, shirt) || !on(world.SlotArmor, armor) || !on(world.SlotCloak, cloak) {
		t.Fatal("依序穿上 T 恤、盔甲、斗篷")
	}
	wear(shirt)
	wear(armor)
	if !on(world.SlotTShirt, shirt) || !on(world.SlotArmor, armor) {
		t.Fatal("有斗篷時不能脫下盔甲或 T 恤")
	}
	wear(cloak)
	wear(shirt)
	if !on(world.SlotTShirt, shirt) {
		t.Fatal("有盔甲時不能脫下 T 恤")
	}
	wear(armor)
	wear(shirt)
	if p.Equip.Get(world.SlotTShirt) != nil {
		t.Fatal("最後應可脫下 T 恤")
	}

	// 受詛咒的裝備脫不下
	armor.Bless = 2
	wear(armor)
	wear(armor)
	if !on(world.SlotArmor, armor) {
		t.Fatal("受詛咒的盔甲不能脫下")
	}

	// 盾牌與臂甲互斥；盾牌會卸下雙手武器
	shield := item(findWearable(t, w.deps.Items, "shield"))
	guarder := item(findWearable(t, w.deps.Items, "guarder"))
	bow := item(findWearable(t, w.deps.Items, "bow"))
	eq.EquipWeapon(p.Session, p, bow, w.deps.Items.Get(bow.ItemID))
	if p.Equip.Weapon() == nil {
		t.Fatal("應能拿弓")
	}
	wear(shield)
	if !on(world.SlotShield, shield) || p.Equip.Weapon() != nil {
		t.Fatal("戴上盾牌應卸下雙手武器")
	}
	wear(guarder)
	if on(world.SlotGuarder, guarder) {
		t.Fatal("戴盾牌時不能戴臂甲")
	}
	wear(shield)
	wear(guarder)
	wear(shield)
	if !on(world.SlotGuarder, guarder) || on(world.SlotShield, shield) {
		t.Fatal("戴臂甲時不能戴盾牌")
	}
	// 臂甲可以搭配雙手武器，兩種穿戴順序都一樣
	eq.EquipWeapon(p.Session, p, bow, w.deps.Items.Get(bow.ItemID))
	if !on(world.SlotGuarder, guarder) || p.Equip.Weapon() != bow {
		t.Fatal("拿雙手武器不應卸下臂甲")
	}
	wear(guarder)
	wear(guarder)
	if !on(world.SlotGuarder, guarder) || p.Equip.Weapon() != bow {
		t.Fatal("穿臂甲不應卸下雙手武器")
	}
	// 受詛咒的雙手武器與盾牌，不能靠穿另一件來脫下
	wear(guarder)
	bow.Bless = 2
	wear(shield)
	if on(world.SlotShield, shield) || p.Equip.Weapon() != bow {
		t.Fatal("受詛咒的雙手武器不能靠戴盾牌脫下")
	}
	bow.Bless = 1
	wear(shield)
	shield.Bless = 2
	dagger := item(findWearable(t, w.deps.Items, "dagger"))
	eq.EquipWeapon(p.Session, p, dagger, w.deps.Items.Get(dagger.ItemID))
	eq.EquipWeapon(p.Session, p, bow, w.deps.Items.Get(bow.ItemID))
	if !on(world.SlotShield, shield) || p.Equip.Weapon() != dagger {
		t.Fatal("受詛咒的盾牌不能靠拿雙手武器脫下，原本的武器也要留著")
	}
	shield.Bless = 1

	// 戒指：兩格滿了且沒解鎖第三、四格時替換第一格
	ringInfo := findWearable(t, w.deps.Items, "ring")
	rings := []*world.InvItem{item(ringInfo), item(ringInfo), item(ringInfo), item(ringInfo), item(ringInfo)}
	for _, r := range rings[:3] {
		wear(r)
	}
	if !on(world.SlotRing1, rings[2]) || !on(world.SlotRing2, rings[1]) {
		t.Fatal("第三只戒指應替換第一格")
	}
	p.Quests = map[int32]int32{79: 255, 80: 255}
	wear(rings[3])
	wear(rings[4])
	if !on(world.SlotRing3, rings[3]) && !on(world.SlotRing4, rings[4]) {
		t.Fatalf("解鎖後應使用第三、四格：%v %v", p.Equip.Get(world.SlotRing3), p.Equip.Get(world.SlotRing4))
	}

	// 沒有空格時，受詛咒的第一只不會被換下，改換第二只；兩只都受詛咒就不能再戴
	p.Quests = nil
	first, second := p.Equip.Get(world.SlotRing1), p.Equip.Get(world.SlotRing2)
	first.Bless = 2
	extra := []*world.InvItem{item(ringInfo), item(ringInfo)}
	wear(extra[0])
	if p.Equip.Get(world.SlotRing1) != first || !on(world.SlotRing2, extra[0]) || second.Equipped {
		t.Fatal("第一只受詛咒時應替換第二只")
	}
	extra[0].Bless = 2
	wear(extra[1])
	if p.Equip.Get(world.SlotRing1) != first || !on(world.SlotRing2, extra[0]) || extra[1].Equipped {
		t.Fatal("兩只都受詛咒時不能再戴")
	}

	// 變身後不能穿戴形態不允許的裝備
	helm := item(findWearable(t, w.deps.Items, "helm"))
	p.PolyID = 29 // floating eye：不能穿任何防具
	wear(helm)
	if on(world.SlotHelm, helm) {
		t.Fatal("變身形態不允許時不能戴頭盔")
	}
	sword := give(t, w.deps, p, 35, 1)
	eq.EquipWeapon(p.Session, p, sword, w.deps.Items.Get(35))
	if p.Equip.Weapon() != nil && p.Equip.Weapon().ObjectID == sword.ObjectID {
		t.Fatal("變身形態不允許時不能拿武器")
	}
}
