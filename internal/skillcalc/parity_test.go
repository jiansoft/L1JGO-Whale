package skillcalc

import (
	"testing"

	lua "github.com/yuin/gopher-lua"

	"github.com/l1jgo/server/internal/luaparity"
)

func TestParityResurrect(t *testing.T) {
	L := luaparity.Load(t, "testdata/legacy_lua", "resurrection.lua")
	found := 0
	for id := -2; id <= 5000; id++ {
		var want *ResurrectResult
		if rt, ok := luaparity.Call(L, "get_resurrect_effect", lua.LNumber(id)).(*lua.LTable); ok {
			want = &ResurrectResult{
				HPRatio: float64(lua.LVAsNumber(rt.RawGetString("hp_ratio"))),
				MPRatio: float64(lua.LVAsNumber(rt.RawGetString("mp_ratio"))),
				FixedHP: luaparity.Int(rt, "fixed_hp"),
			}
		}
		got := ResurrectEffect(id)
		if (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Fatalf("get_resurrect_effect(%d)：Go=%+v Lua=%+v", id, got, want)
		}
		if got != nil {
			found++
		}
	}
	if found != len(resurrectEffects) {
		t.Fatalf("Go 有 %d 筆，Lua 比對到 %d 筆", len(resurrectEffects), found)
	}
}

func TestParitySpellTiers(t *testing.T) {
	L := luaparity.Load(t, "testdata/legacy_lua", "spellshop.lua")
	for class := -2; class <= 9; class++ {
		var want []SpellTier
		if rt, ok := luaparity.Call(L, "get_spell_tiers", lua.LNumber(class)).(*lua.LTable); ok {
			rt.ForEach(func(_, v lua.LValue) {
				if row, ok := v.(*lua.LTable); ok {
					want = append(want, SpellTier{
						MinSkillLevel: luaparity.Int(row, "min_skill_level"), MaxSkillLevel: luaparity.Int(row, "max_skill_level"),
						MinCharLevel: luaparity.Int(row, "min_char_level"), Cost: luaparity.Int(row, "cost"),
					})
				}
			})
		}
		got := SpellTiers(class)
		if len(got) != len(want) {
			t.Fatalf("職業 %d：Go=%v Lua=%v", class, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("職業 %d 第 %d 段：Go=%+v Lua=%+v", class, i, got[i], want[i])
			}
		}
	}
}
