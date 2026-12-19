package expcalc

import (
	"math/rand"
	"testing"
)

func TestParityExpTable(t *testing.T) {
	L := legacyLua(t)
	for level := -5; level <= MaxLevel+10; level++ {
		if got, want := ForLevel(level), callInt(t, L, "exp_for_level", level); got != want {
			t.Fatalf("exp_for_level(%d)：Go=%d Lua=%d", level, got, want)
		}
	}
	// 每個等級門檻的前後一點，以及隨機經驗值。
	var exps []int
	for lv := 1; lv <= MaxLevel+1; lv++ {
		base := ForLevel(lv)
		exps = append(exps, base-1, base, base+1)
	}
	r := rand.New(rand.NewSource(7))
	for range 5000 {
		exps = append(exps, r.Intn(MaxExp+100000)-1000)
	}
	for _, exp := range exps {
		if got, want := LevelFromExp(exp), callInt(t, L, "level_from_exp", exp); got != want {
			t.Fatalf("level_from_exp(%d)：Go=%d Lua=%d", exp, got, want)
		}
	}
}

// 找回經驗與死亡扣經驗：Go 改用千分比整數運算，舊 Lua 用浮點比例；逐等級確認結果完全相同。
func TestParityDeathAndResExp(t *testing.T) {
	L := legacyLua(t)
	check := func(name string, got, want int, args ...int) {
		t.Helper()
		if got != want {
			t.Fatalf("%s%v：Go=%d Lua=%d", name, args, got, want)
		}
	}
	for level := -5; level <= MaxLevel+10; level++ {
		check("calc_res_exp", ResExp(level), callInt(t, L, "calc_res_exp", level), level)
		for _, lawful := range []int{-32768, -1, 0, 1, 32767} {
			check("calc_res_exp_cost", ResExpCost(level, lawful), callInt(t, L, "calc_res_exp_cost", level, lawful), level, lawful)
		}
		for _, exp := range []int{-10, 0, 1, 1000, ForLevel(level), ForLevel(level) + 5000, MaxExp} {
			check("calc_death_exp_penalty", DeathPenalty(level, exp), callInt(t, L, "calc_death_exp_penalty", level, exp), level, exp)
		}
	}
}
