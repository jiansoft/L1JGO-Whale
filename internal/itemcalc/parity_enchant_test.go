package itemcalc

import (
	"testing"

	lua "github.com/yuin/gopher-lua"

	"github.com/l1jgo/server/internal/luaparity"
)

func TestParityEnchant(t *testing.T) {
	L := luaparity.Load(t, "testdata/legacy_lua", "enchant.lua")
	in := luaparity.NewInputs()
	rates := []float64{0, 0.01, 0.1, 0.125, 0.3, 0.52, 0.99, 1}
	for i := range cases * 2 {
		ctx := EnchantContext{
			ScrollBless: in.Between(0, 2), EnchantLvl: in.Between(-10, 20), SafeEnchant: in.Between(0, 8),
			Category: in.Between(1, 2), WeaponChance: rates[in.Pick(len(rates))], ArmorChance: rates[in.Pick(len(rates))],
		}
		legacy := func() EnchantResult {
			rt, ok := luaparity.Call(L, "calc_enchant", luaparity.Table(L, map[string]any{
				"scroll_bless": ctx.ScrollBless, "enchant_lvl": ctx.EnchantLvl, "safe_enchant": ctx.SafeEnchant,
				"category": ctx.Category, "weapon_chance": ctx.WeaponChance, "armor_chance": ctx.ArmorChance,
			})).(*lua.LTable)
			if !ok {
				return EnchantResult{Result: "fail"}
			}
			return EnchantResult{Result: lua.LVAsString(rt.RawGetString("result")), Amount: luaparity.Int(rt, "amount")}
		}
		l, g, ln, gn := luaparity.SameRandom(int64(i), legacy, func() EnchantResult { return Enchant(ctx) })
		if l != g || ln != gn {
			t.Fatalf("強化 %+v：Go=%+v Lua=%+v 亂數序列相同=%v", ctx, g, l, ln == gn)
		}
	}
}

func TestParityPotions(t *testing.T) {
	L := luaparity.Load(t, "testdata/legacy_lua", "potions.lua")
	found := 0
	for id := -1; id <= 300000; id++ {
		var want *PotionEffect
		if rt, ok := luaparity.Call(L, "get_potion_effect", lua.LNumber(id)).(*lua.LTable); ok {
			want = &PotionEffect{
				Type: lua.LVAsString(rt.RawGetString("type")), Amount: luaparity.Int(rt, "amount"), Range: luaparity.Int(rt, "range"),
				Duration: luaparity.Int(rt, "duration"), BraveType: luaparity.Int(rt, "brave_type"), GfxID: luaparity.Int(rt, "gfx"),
				SP: luaparity.Int(rt, "sp"), ClassRestrict: lua.LVAsString(rt.RawGetString("class_restrict")),
			}
		}
		got := PotionFor(id)
		if (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Fatalf("get_potion_effect(%d)：Go=%+v Lua=%+v", id, got, want)
		}
		if got != nil {
			found++
		}
	}
	if found != len(potions) {
		t.Fatalf("Go 有 %d 筆藥水，Lua 比對到 %d 筆", len(potions), found)
	}
}
