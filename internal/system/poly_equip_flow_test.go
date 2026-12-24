package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// 變身時只脫下該外型不能用的裝備，變身中也只能穿上允許的（Java: L1PolyMorph、L1PcInventory.takeoffEquip）。
func TestPolymorphKeepsAllowedEquipment(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	eq := w.deps.Equip.(*EquipSystem)
	resetPlayer(p, 0)
	p.Level = 90
	equip := func(typ string) *world.InvItem {
		info := findWearable(t, w.deps.Items, typ)
		it := give(t, w.deps, p, info.ItemID, 1)
		it.Bless = 1
		if info.Category == data.CategoryWeapon {
			eq.EquipWeapon(p.Session, p, it, info)
		} else {
			eq.EquipArmor(p.Session, p, it, info)
		}
		w.drain()
		return it
	}

	worn := map[string]*world.InvItem{}
	for _, typ := range []string{"tohandsword", "helm", "armor", "cloak", "glove", "boots", "amulet", "ring", "belt", "earring"} {
		worn[typ] = equip(typ)
		if !worn[typ].Equipped {
			t.Fatalf("變身前應能穿上 %s", typ)
		}
	}

	// 哥布林：能拿雙手劍、戴頭盔、穿盔甲、戴手套與戒指，其他都要脫下
	w.deps.Polymorph.DoPoly(p, 3861, 60, data.PolyCauseNPC)
	w.drain()
	if p.TempCharGfx != 3861 {
		t.Fatalf("沒有變身，外型=%d", p.TempCharGfx)
	}
	keep := map[string]bool{"tohandsword": true, "helm": true, "armor": true, "glove": true, "ring": true}
	for typ, it := range worn {
		if it.Equipped != keep[typ] {
			t.Errorf("變成哥布林後 %s 穿著=%v，應為 %v", typ, it.Equipped, keep[typ])
		}
	}
	if want := world.WeaponVisualID("tohandsword"); p.CurrentWeapon != want {
		t.Errorf("武器外觀=%d，應為 %d", p.CurrentWeapon, want)
	}

	// 變身中換裝：鈍器可以，矛與靴子不行
	if mace := equip("blunt"); p.Equip.Weapon() != mace {
		t.Error("哥布林應能換拿鈍器")
	}
	mace := p.Equip.Weapon()
	if equip("spear"); p.Equip.Weapon() != mace {
		t.Error("哥布林不能拿矛，原本的武器要留著")
	}
	if equip("boots").Equipped {
		t.Error("哥布林不能穿靴子")
	}
}
