package itemcalc

import (
	"math/rand"
	"testing"
)

func tally(n int, ctx EnchantContext) map[string]int {
	out := map[string]int{}
	for range n {
		out[Enchant(ctx).Result]++
	}
	return out
}

func near(t *testing.T, name string, got, n int, want float64) {
	t.Helper()
	if r := float64(got) / float64(n); r < want-0.015 || r > want+0.015 {
		t.Errorf("%s 比例 %.3f，應約 %.3f", name, r, want)
	}
}

func TestEnchantCursedScroll(t *testing.T) {
	if r := Enchant(EnchantContext{ScrollBless: 2, EnchantLvl: 3}); r != (EnchantResult{Result: "minus", Amount: 1}) {
		t.Errorf("詛咒卷軸扣 1 級：%+v", r)
	}
	if r := Enchant(EnchantContext{ScrollBless: 2, EnchantLvl: -6}); r.Result != "minus" {
		t.Errorf("-6 還能再扣：%+v", r)
	}
	if r := Enchant(EnchantContext{ScrollBless: 2, EnchantLvl: -7}); r != (EnchantResult{Result: "break"}) {
		t.Errorf("-7 以下再用會消失：%+v", r)
	}
}

func TestEnchantBelowSafeAlwaysSucceeds(t *testing.T) {
	rand.Seed(1)
	for range 500 {
		if r := Enchant(EnchantContext{ScrollBless: 1, EnchantLvl: 5, SafeEnchant: 6, Category: 2}); r != (EnchantResult{Result: "success", Amount: 1}) {
			t.Fatalf("一般卷軸安全值以下 +1：%+v", r)
		}
	}
	// 祝福卷軸：+0~2 為 31/45/24%、+3~5 為 50/50%、+6 以上固定 +1
	const n = 40000
	amounts := func(lvl int) map[int]int {
		out := map[int]int{}
		for range n {
			out[Enchant(EnchantContext{ScrollBless: 0, EnchantLvl: lvl, SafeEnchant: 20, Category: 1}).Amount]++
		}
		return out
	}
	low := amounts(1)
	near(t, "+1", low[1], n, 0.31)
	near(t, "+2", low[2], n, 0.45)
	near(t, "+3", low[3], n, 0.24)
	mid := amounts(4)
	near(t, "+1", mid[1], n, 0.5)
	near(t, "+2", mid[2], n, 0.5)
	if len(mid) != 2 {
		t.Errorf("+3~5 只會 +1 或 +2：%v", mid)
	}
	if high := amounts(7); len(high) != 1 || high[1] != n {
		t.Errorf("+6 以上固定 +1：%v", high)
	}
}

func TestEnchantWeaponChance(t *testing.T) {
	rand.Seed(2)
	const n = 100000
	// 設定 10%：+8 以下 (100 + 30) / 3 = 43 → 擲 1..100 小於 43，成功 42%
	got := tally(n, EnchantContext{ScrollBless: 1, EnchantLvl: 5, SafeEnchant: 0, Category: 1, WeaponChance: 0.1})
	near(t, "武器 +5 成功", got["success"], n, 0.42)
	near(t, "武器 +5 失敗", got["break"], n, 0.58)
	if got["nochange"] != 0 {
		t.Error("+9 以下沒有白光")
	}
	// +9 以上 (100 + 30) / 6 = 21：成功 20%、白光 21%（21 <= 擲骰 < 42）、其餘 59% 消失
	got = tally(n, EnchantContext{ScrollBless: 1, EnchantLvl: 9, SafeEnchant: 0, Category: 1, WeaponChance: 0.1})
	near(t, "武器 +9 成功", got["success"], n, 0.20)
	near(t, "武器 +9 白光", got["nochange"], n, 0.21)
	near(t, "武器 +9 消失", got["break"], n, 0.59)
}

func TestEnchantArmorChance(t *testing.T) {
	rand.Seed(3)
	const n = 100000
	// 防具 52%、+4：(100 + 4×52) / 4 = 77 → 成功 76%
	got := tally(n, EnchantContext{ScrollBless: 1, EnchantLvl: 4, SafeEnchant: 4, Category: 2, ArmorChance: 0.52})
	near(t, "防具 +4 成功", got["success"], n, 0.76)
	// 安全值 0（骨製／黑米索莉）強化等級 +2：+0 時 eLvl 2 → (100 + 104) / 2 = 102 → 必成功
	got = tally(n, EnchantContext{ScrollBless: 1, EnchantLvl: 0, SafeEnchant: 0, Category: 2, ArmorChance: 0.52})
	if got["success"] != n {
		t.Errorf("骨製防具 +0 機率超過 100%%：%v", got)
	}
	// 負強化等級低於安全值，一律成功（不會走到機率公式）
	got = tally(n, EnchantContext{ScrollBless: 1, EnchantLvl: -5, SafeEnchant: 0, Category: 2, ArmorChance: 0.52})
	if got["success"] != n {
		t.Errorf("低於安全值必成功：%v", got)
	}
	// +9 以上：(100 + 9×52) / 18 = 32 → 成功 31%、白光 32%
	got = tally(n, EnchantContext{ScrollBless: 1, EnchantLvl: 9, SafeEnchant: 6, Category: 2, ArmorChance: 0.52})
	near(t, "防具 +9 成功", got["success"], n, 0.31)
	near(t, "防具 +9 白光", got["nochange"], n, 0.32)
}

func TestFloorDivNegative(t *testing.T) {
	if floorDiv(-7, 3) != -3 || floorDiv(7, 3) != 2 || floorDiv(-6, 3) != -2 {
		t.Fatal("floorDiv 要向下取整")
	}
}

func TestPotions(t *testing.T) {
	if PotionFor(1) != nil || PotionFor(-5) != nil {
		t.Error("不是藥水回傳 nil")
	}
	heal := PotionFor(40010)
	if heal == nil || heal.Type != "heal" || heal.Amount != 15 || heal.GfxID != 189 {
		t.Fatalf("治癒藥水 %+v", heal)
	}
	heal.Amount = 9999
	if PotionFor(40010).Amount != 15 {
		t.Error("回傳值要是獨立副本")
	}
	if b := PotionFor(49158); b == nil || b.BraveType != 5 || b.ClassRestrict != "DKIL" {
		t.Errorf("生命之樹果實 %+v", b)
	}
	if m := PotionFor(41404); m == nil || m.Type != "mana" || m.Amount != 80 || m.Range != 21 {
		t.Errorf("庫傑的靈藥 %+v", m)
	}
	// 每個種類至少有一筆，且每種都有必要欄位
	kinds := map[string]int{}
	for id, p := range potions {
		kinds[p.Type]++
		switch p.Type {
		case "heal", "mana":
			if p.Amount <= 0 {
				t.Errorf("%d 缺少回復量", id)
			}
		case "haste", "brave", "wisdom", "blue_potion", "eva_breath", "third_speed", "blind":
			if p.Duration <= 0 {
				t.Errorf("%d 缺少持續時間", id)
			}
		case "cure_poison":
		default:
			t.Errorf("%d 未知種類 %q", id, p.Type)
		}
	}
	for _, k := range []string{"heal", "mana", "haste", "brave", "wisdom", "blue_potion", "eva_breath", "third_speed", "blind", "cure_poison"} {
		if kinds[k] == 0 {
			t.Errorf("沒有 %s 種類的藥水", k)
		}
	}
}
