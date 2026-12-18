package scripting

import "testing"

// 武器安定值以上的成功率照 Java Enchant.scrollOfEnchantWeapon：
// +8 以下固定 (100+3C)/3，+9 以上 (100+3C)/6，且 +9 以上另有同寬的「沒有變化」區間。
func TestWeaponEnchantRateLikeJava(t *testing.T) {
	e := newStatCombatTestEngine(t)
	const n = 20000
	rate := func(lvl int, chance float64) map[string]float64 {
		got := map[string]float64{}
		for range n {
			r := e.CalcEnchant(EnchantContext{ScrollBless: 1, EnchantLvl: lvl, SafeEnchant: 6, Category: 1, WeaponChance: chance})
			got[r.Result]++
		}
		for k := range got {
			got[k] /= n
		}
		return got
	}
	near := func(name string, got, want float64) {
		t.Helper()
		if got < want-0.025 || got > want+0.025 {
			t.Errorf("%s：%.3f，預期約 %.3f", name, got, want)
		}
	}

	// C=10：(100+30)/3=43 → rnd 1..42 成功 = 42%；不隨等級遞減
	near("+6 成功", rate(6, 0.10)["success"], 0.42)
	near("+8 成功", rate(8, 0.10)["success"], 0.42)
	// +9：(100+30)/6=21 → 成功 20%、21..41 沒有變化 21%、其餘損毀
	r9 := rate(9, 0.10)
	near("+9 成功", r9["success"], 0.20)
	near("+9 沒有變化", r9["nochange"], 0.21)
	near("+9 損毀", r9["break"], 0.59)
	// C=100：(100+300)/3 > 100，+8 以下必定成功
	if r := rate(8, 1.0); r["success"] != 1 {
		t.Fatalf("C=100 時 +8 以下應必定成功：%v", r)
	}
}
