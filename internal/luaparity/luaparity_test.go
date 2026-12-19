package luaparity

import (
	"math/rand"
	"testing"

	lua "github.com/yuin/gopher-lua"
)

func TestLoadAndCall(t *testing.T) {
	L := Load(t, "testdata", "sample.lua")
	if got := CallInt(L, "double", 21); got != 42 {
		t.Errorf("double(21)=%d", got)
	}
	if Call(L, "boom") != nil || CallInt(L, "boom") != 0 {
		t.Error("Lua 出錯時 Call 回 nil、CallInt 回 0")
	}
}

func TestTableAndFields(t *testing.T) {
	L := lua.NewState()
	defer L.Close()
	tbl := Table(L, map[string]any{"n": 7, "i32": int32(8), "f": 1.5, "ok": true, "no": false, "s": "x"})
	if Int(tbl, "n") != 7 || Int(tbl, "i32") != 8 || Int(tbl, "f") != 1 || Int(tbl, "missing") != 0 {
		t.Error("Int 讀值錯誤")
	}
	if !Bool(tbl, "ok") || Bool(tbl, "no") || Bool(tbl, "missing") || tbl.RawGetString("s").String() != "x" {
		t.Error("Bool／字串讀值錯誤")
	}
	defer func() {
		if recover() == nil {
			t.Error("不支援的型別應 panic")
		}
	}()
	Table(L, map[string]any{"bad": []int{1}})
}

// Lua 的 math.random 與 Go 的全域 rand 共用同一個亂數源：同種子結果與後續亂數一致。
func TestSameRandom(t *testing.T) {
	L := Load(t, "testdata", "sample.lua")
	for seed := range int64(50) {
		l, g, ln, gn := SameRandom(seed,
			func() int { return CallInt(L, "dice") },
			func() int { return rand.Intn(6) + 1 })
		if l != g || ln != gn {
			t.Fatalf("seed %d：Lua=%d Go=%d 後續亂數 %d/%d", seed, l, g, ln, gn)
		}
	}
	// 少用一次亂數，後續亂數就會不同，SameRandom 要能偵測
	_, _, ln, gn := SameRandom(1, func() int { return CallInt(L, "dice") }, func() int { return 0 })
	if ln == gn {
		t.Error("消耗次數不同應得到不同的後續亂數")
	}
}

func TestInputs(t *testing.T) {
	a, b := NewInputs(), NewInputs()
	for range 100 {
		x := a.Between(-3, 3)
		if x < -3 || x > 3 || x != b.Between(-3, 3) {
			t.Fatal("Between 應在範圍內且可重現")
		}
	}
	if p := a.Pick(5); p < 0 || p > 4 {
		t.Error("Pick 超出範圍")
	}
	hit := 0
	for range 4000 {
		if a.Chance(4) {
			hit++
		}
	}
	if hit < 800 || hit > 1200 {
		t.Errorf("Chance(4) 命中 %d/4000", hit)
	}
}
