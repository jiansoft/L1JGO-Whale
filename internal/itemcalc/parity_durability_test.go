package itemcalc

import (
	"testing"

	lua "github.com/yuin/gopher-lua"

	"github.com/l1jgo/server/internal/luaparity"
)

const cases = 20000

func TestParityDurability(t *testing.T) {
	L := luaparity.Load(t, "testdata/legacy_lua", "durability.lua")
	in := luaparity.NewInputs()
	for i := range cases {
		ctx := DurabilityContext{EnchantLvl: in.Between(-10, 15), Bless: in.Between(0, 2), CurrentDurability: in.Between(0, 25)}
		l, g, ln, gn := luaparity.SameRandom(int64(i),
			func() DurabilityResult {
				rt, ok := luaparity.Call(L, "calc_durability_damage", luaparity.Table(L, map[string]any{
					"enchant_lvl": ctx.EnchantLvl, "bless": ctx.Bless, "current_durability": ctx.CurrentDurability,
				})).(*lua.LTable)
				if !ok {
					return DurabilityResult{MaxDurability: ctx.EnchantLvl + 5}
				}
				return DurabilityResult{ShouldDamage: luaparity.Bool(rt, "should_damage"), MaxDurability: luaparity.Int(rt, "max_durability")}
			},
			func() DurabilityResult { return DurabilityDamage(ctx) })
		if l != g || ln != gn {
			t.Fatalf("耐久 %+v：Go=%+v Lua=%+v 亂數序列相同=%v", ctx, g, l, ln == gn)
		}
	}
}
