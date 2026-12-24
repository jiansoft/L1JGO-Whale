package combat

import (
	"math"
	"testing"
)

func TestStatTables(t *testing.T) {
	for _, tt := range []struct {
		name string
		tbl  *[maxIndex + 1]int
		want map[int]int
	}{
		{"力量命中", &strHit, map[int]int{-1: -2, 0: -2, 1: -2, 8: -2, 9: -1, 11: 0, 18: 3, 26: 6, 27: 7, 44: 12, 45: 13, 59: 17, 60: 17, 500: 17}},
		{"敏捷命中", &dexHit, map[int]int{1: -2, 6: -2, 7: -1, 10: 0, 11: 1, 18: 4, 19: 5, 30: 16, 33: 19, 45: 23, 46: 23, 60: 28, 127: 28}},
		{"力量傷害", &strDmg, map[int]int{0: -6, 1: -5, 10: -1, 18: 3, 22: 5, 23: 6, 28: 7, 29: 8, 32: 9, 33: 10, 34: 11, 36: 11, 37: 12, 127: 34}},
		{"敏捷傷害", &dexDmg, map[int]int{0: 0, 14: 0, 15: 1, 18: 4, 20: 4, 21: 5, 24: 5, 25: 6, 34: 9, 36: 9, 37: 10, 127: 32}},
		{"智力魔法命中", &intMagicHit, map[int]int{22: 0, 23: 1, 26: 2}},
	} {
		for stat, want := range tt.want {
			if got := lookup(tt.tbl, stat); got != want {
				t.Errorf("%s[%d]=%d，應為 %d", tt.name, stat, got, want)
			}
		}
	}
	for stat, want := range map[int]int{24: 0, 25: 1, 34: 1, 35: 2, 44: 2, 45: 5, 99: 5} {
		if got := pureStatBonus(stat); got != want {
			t.Errorf("pureStatBonus(%d)=%d，應為 %d", stat, got, want)
		}
	}
}

func TestClassFeatures(t *testing.T) {
	for _, tt := range []struct{ class, defense, hit, melee, bow int }{
		{0, 10, 12, 0, 0}, {1, 15, 20, 6, 0}, {2, 10, 12, 0, 6}, {3, 6, 0, 0, 0},
		{4, 7, 20, 6, 0}, {5, 10, 20, 6, 0}, {6, 10, 12, 0, 0}, {7, 0, 0, 0, 0}, {-1, 0, 0, 0, 0},
	} {
		got := [...]int{ACDefenseMax(tt.class, 30), classHitBonus(tt.class, 60), classDmgBonus(tt.class, 60, false), classDmgBonus(tt.class, 60, true)}
		if want := [...]int{tt.defense, tt.hit, tt.melee, tt.bow}; got != want {
			t.Errorf("職業 %d 的防禦上限、命中、近戰與射擊傷害=%v，應為 %v", tt.class, got, want)
		}
	}
	if ACDefense(1, 10) != 0 || ACDefense(1, 15) != 0 {
		t.Error("防禦 10 以上沒有減傷")
	}
	low, high := math.MaxInt, 0
	for range 5000 {
		d := ACDefense(1, -20)
		low, high = min(low, d), max(high, d)
	}
	if low != 0 || high != 15 {
		t.Errorf("騎士防禦 -20 的減傷是 %d～%d，應為 0～15", low, high)
	}
}

const strikes = 20000

// rateOf 是重複很多次之後 ok 成立的比例（%）。
func rateOf(ok func() bool) float64 {
	n := 0
	for range strikes {
		if ok() {
			n++
		}
	}
	return float64(n) * 100 / strikes
}

func near(t *testing.T, name string, got, want, tolerance float64) {
	t.Helper()
	if math.Abs(got-want) > tolerance {
		t.Errorf("%s是 %.1f，應約 %.1f", name, got, want)
	}
}

func TestRollHit(t *testing.T) {
	for _, tt := range []struct {
		name               string
		hit, defense, evad int
		want               float64
	}{
		{"命中再高，擲 1 也會失手", 500, 0, 0, 95},
		{"命中再低，擲 20 也會打中", -500, 0, 0, 5},
		{"攻擊值要大於防禦值", 0, 10, 0, 50},
		{"迴避 5 讓擲 6 以下都失手，也擲不出必中的 20", 500, 0, 5, 70},
		{"負的迴避更容易被打中", 0, 10, -5, 75},
	} {
		near(t, tt.name, rateOf(func() bool { return RollHit(tt.hit, tt.defense, tt.evad) }), tt.want, 1.5)
	}
}

func TestStrikeHitRate(t *testing.T) {
	base := PlayerStrike{Class: 3, Level: 10, STR: 11, DEX: 9, WeaponDice: 10, WeaponBonus: 10, TargetAC: 0} // 能力值沒有加減命中
	for _, tt := range []struct {
		name   string
		change func(*PlayerStrike)
		want   float64
	}{
		{"沒有加成", func(*PlayerStrike) {}, 50},
		{"命中加成", func(s *PlayerStrike) { s.Hit = 4 }, 70},
		{"力量與敏捷都算命中", func(s *PlayerStrike) { s.STR, s.DEX = 18, 18 }, 85},
		{"職業命中", func(s *PlayerStrike) { s.Class = 1 }, 65},
		{"射擊也看力量", func(s *PlayerStrike) { s.Ranged, s.STR = true, 18 }, 65},
		{"怪物的負防禦是固定值", func(s *PlayerStrike) { s.TargetAC = -5 }, 25},
		{"玩家的負防禦要擲骰", func(s *PlayerStrike) { s.TargetAC, s.TargetIsPlayer = -6, true }, 25}, // 防禦 11～19，平均少 5 格
		{"迴避 5", func(s *PlayerStrike) { s.TargetDodge = 5 }, 25},
		{"遠距離迴避 40%", func(s *PlayerStrike) { s.TargetER = 40 }, 30},
		{"遠距離迴避 100%", func(s *PlayerStrike) { s.TargetER = 100 }, 0},
		{"奇古獸必中", func(s *PlayerStrike) { s.Sure, s.TargetAC, s.TargetER = true, -100, 100 }, 100},
	} {
		s := base
		tt.change(&s)
		near(t, tt.name, rateOf(func() bool { return s.Attack().IsHit }), tt.want, 1.5)
	}
}

func TestStrikeDamage(t *testing.T) {
	sure := PlayerStrike{Sure: true, Class: 3, Level: 60, STR: 11, DEX: 14, WeaponDice: 6} // 力量 11 傷害 0
	for _, tt := range []struct {
		name      string
		change    func(*PlayerStrike)
		low, high int
	}{
		{"武器骰", func(*PlayerStrike) {}, 1, 6},
		{"力量 18", func(s *PlayerStrike) { s.STR = 18 }, 4, 9},
		{"騎士每 10 級多 1 點", func(s *PlayerStrike) { s.Class = 1 }, 7, 12},
		{"各種加成", func(s *PlayerStrike) { s.WeaponBonus, s.AttrBonus, s.DmgMod = 7, 5, 3 }, 16, 21},
		{"烈焰之魂取最大值", func(s *PlayerStrike) { s.MaxDice = true }, 6, 6},
		{"空手只有 1～2，其他加成都不算", func(s *PlayerStrike) { s.Fist, s.DmgMod = true, 50 }, 1, 2},
		{"箭矢骰，弓本身不擲", func(s *PlayerStrike) { s.Ranged, s.AmmoDice = true, 4 }, 1, 4},
		{"敏捷 18 與妖精的等級加成", func(s *PlayerStrike) { s.Ranged, s.AmmoDice, s.DEX, s.Class = true, 4, 18, 2 }, 11, 14},
		{"沒有箭矢傷害只剩加成", func(s *PlayerStrike) { s.Ranged, s.DmgMod = true, 9 }, 9, 9},
		{"防禦沒有減少傷害", func(s *PlayerStrike) { s.TargetIsPlayer, s.TargetAC = true, -100 }, 1, 6},
	} {
		s := sure
		tt.change(&s)
		low, high := math.MaxInt, 0
		for range 2000 {
			r := s.Attack()
			low, high = min(low, r.Damage), max(high, r.Damage)
		}
		if low != tt.low || high != tt.high {
			t.Errorf("%s：傷害 %d～%d，應為 %d～%d", tt.name, low, high, tt.low, tt.high)
		}
	}

	sure.DmgMod = -50
	if r := sure.Attack(); r != (CombatResult{}) {
		t.Errorf("傷害被扣到 0 以下算沒打中：%+v", r)
	}
}

func TestStrikeWeaponChances(t *testing.T) {
	base := PlayerStrike{Sure: true, Class: 3, STR: 11, WeaponDice: 10, WeaponBonus: 6, AttrBonus: 5, DmgMod: 3}

	claw := base
	claw.MaxHitChance = 33
	near(t, "鋼爪打出最大傷害的機率", rateOf(func() bool {
		r := claw.Attack()
		if (r.Damage == 24) != (r.Effect == EffectClaw) {
			t.Fatalf("爪痕只在最大傷害時出現：%+v", r)
		}
		return r.Effect == EffectClaw
	}), 33+67*0.1, 1.5)

	edoryu := base
	edoryu.DoubleHitChance = 25
	near(t, "雙刀雙擊的機率", rateOf(func() bool {
		r := edoryu.Attack()
		if doubled := r.Effect == EffectDoubleHit; doubled && (r.Damage < 22 || r.Damage > 40 || r.Damage%2 != 0) || !doubled && r.Damage > 24 {
			t.Fatalf("雙擊只加倍武器骰與武器加成：%+v", r)
		}
		return r.Effect == EffectDoubleHit
	}), 25, 1.5)

	broken := base
	broken.MaxDice, broken.DoubleBreakChance = true, 33
	near(t, "雙重破壞的機率", rateOf(func() bool {
		switch d := broken.Attack().Damage; d {
		case 24:
			return false
		case 45: // (10+6+5)×2+3
			return true
		default:
			t.Fatalf("雙重破壞連屬性傷害一起加倍，傷害 %d", d)
			return false
		}
	}), 33, 1.5)
}

// 用 l1j-tw 的公式另外算出來的命中率與平均傷害，確認整條公式接起來是對的。
func TestStrikeAverage(t *testing.T) {
	knight := PlayerStrike{Class: 1, Level: 50, STR: 18, DEX: 12, WeaponDice: 14, WeaponBonus: 7, Hit: 3, TargetIsPlayer: true}
	total := func(s PlayerStrike) float64 {
		sum := 0
		for range strikes {
			sum += s.Attack().Damage
		}
		return float64(sum) / strikes
	}
	average := func(s PlayerStrike) (want float64) { // 逐一列舉 d20 與防禦骰
		rate := s.Level + 3 + 1 + s.Level/3 + s.Hit - 10
		sides := -s.TargetAC * 3 / 2
		for d20 := 1; d20 <= 20; d20++ {
			for def := 1; def <= sides; def++ {
				if d20 == 20 || d20 > 1 && d20+rate > 10+def {
					want++
				}
			}
		}
		return want / float64(20*sides) * (7.5 + 7 + 3 + 5)
	}
	for _, ac := range []int{-40, -70, -100} {
		knight.TargetAC = ac
		near(t, "50 級騎士的平均傷害", total(knight), average(knight), 0.4)
	}
}
