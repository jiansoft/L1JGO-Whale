package combat

import (
	"math/rand"
	"testing"

	lua "github.com/yuin/gopher-lua"
)

const parityCases = 20000

// inputs 用獨立亂數源產生測試輸入，不干擾被測的全域亂數。
type inputs struct{ r *rand.Rand }

func newInputs() inputs { return inputs{rand.New(rand.NewSource(20261219))} }

func (in inputs) between(lo, hi int) int { return lo + in.r.Intn(hi-lo+1) }

func TestParityPureStat(t *testing.T) {
	L := legacyLua(t)
	for s := -5; s <= 130; s++ {
		want := int(lua.LVAsNumber(callLegacy(L, "pure_stat_bonus", lua.LNumber(s))))
		if got := pureStatBonus(s); got != want {
			t.Fatalf("pure_stat_bonus(%d)：Go=%d Lua=%d", s, got, want)
		}
	}
}

func TestParityMagicLevel(t *testing.T) {
	L := legacyLua(t)
	for class := -1; class <= 8; class++ {
		for v := -20; v <= 150; v++ {
			want := int(lua.LVAsNumber(callLegacy(L, "get_magic_level", lua.LNumber(class), lua.LNumber(v))))
			// 法師與幻術士已刻意改成 l1j-tw 的係數，見 TestMagicLevel。
			if got := MagicLevel(class, v); got != want && class != 3 && class != 6 {
				t.Fatalf("get_magic_level(%d,%d)：Go=%d Lua=%d", class, v, got, want)
			}
		}
	}
}
