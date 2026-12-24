package data

import (
	"slices"
	"testing"
)

// 變身時能用的裝備對齊 l1j-tw 的 L1PolyMorph；限制值與 polymorphs.sql 相同，這裡挑代表。
func TestPolymorphEquipLimitsMatchJava(t *testing.T) {
	const dir = "../../data/yaml/"
	polys, err := LoadPolymorphTable(dir + "polymorph_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	weapons := []string{"sword", "dagger", "tohandsword", "blunt", "tohandblunt", "staff", "tohandstaff",
		"spear", "singlespear", "bow", "singlebow", "gauntlet", "claw", "edoryu", "kiringku", "tohandkiringku", "chainsword"}
	armors := []string{"helm", "amulet", "earring", "T", "armor", "cloak", "belt", "shield", "glove", "ring", "boots", "guarder"}
	tests := []struct {
		id     int32
		name   string
		weapon []string
		armor  []string
	}{
		{938, "beagle", nil, []string{"amulet"}},
		{1037, "giant ant", nil, []string{"T", "shield"}},
		{2388, "death", nil, []string{"cloak"}},
		{3126, "fire bowman morph", []string{"bow", "singlebow", "gauntlet"}, armors},
		{3861, "goblin",
			[]string{"sword", "dagger", "tohandsword", "blunt", "tohandblunt", "staff", "tohandstaff", "claw", "edoryu", "kiringku", "tohandkiringku"},
			[]string{"helm", "armor", "shield", "glove", "ring"}},
		{3888, "baphomet",
			[]string{"sword", "dagger", "tohandsword", "blunt", "tohandblunt", "staff", "tohandstaff", "claw", "edoryu", "kiringku", "tohandkiringku"},
			[]string{"amulet", "T", "armor", "cloak", "shield", "glove", "ring"}},
		{4923, "black knight morph",
			[]string{"blunt", "tohandblunt", "staff", "tohandstaff", "spear", "singlespear", "chainsword"}, armors},
		{6002, "spirit of earth boss", []string{"blunt", "tohandblunt"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := polys.GetByID(tt.id)
			if p == nil || p.Name != tt.name {
				t.Fatalf("變身 %d = %+v", tt.id, p)
			}
			for _, w := range weapons {
				if got, want := p.IsWeaponEquipable(w), slices.Contains(tt.weapon, w); got != want {
					t.Errorf("武器 %s 可用=%v，應為 %v", w, got, want)
				}
			}
			for _, a := range armors {
				if got, want := p.IsArmorEquipable(a), slices.Contains(tt.armor, a); got != want {
					t.Errorf("防具 %s 可用=%v，應為 %v", a, got, want)
				}
			}
		})
	}
}

// 道具資料裡的每一種武器類型都要有變身旗標；漏掉的類型在任何變身下都會被強制脫下。
func TestEveryWeaponTypeHasPolymorphFlag(t *testing.T) {
	const dir = "../../data/yaml/"
	items, err := LoadItemTable(dir+"weapon_list.yaml", dir+"armor_list.yaml", dir+"etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	all := &PolymorphInfo{WeaponEquip: 2047}
	for _, info := range items.items {
		if info.Category == CategoryWeapon && !all.IsWeaponEquipable(info.Type) {
			t.Errorf("%d %s 的類型 %s 沒有變身旗標", info.ItemID, info.Name, info.Type)
		}
	}
}
