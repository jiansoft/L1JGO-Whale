package combat

import (
	"math/rand"
	"testing"
)

func TestStatTablesMatchYiweiAttackList(t *testing.T) {
	cases := []struct {
		name string
		tbl  *[maxIndex + 1]int
		stat int
		want int
	}{
		{"STR_HIT", &strHit, 7, 4}, {"STR_HIT", &strHit, 8, 5}, {"STR_HIT", &strHit, 18, 12},
		{"STR_DMG", &strDmg, 9, 2}, {"STR_DMG", &strDmg, 18, 7},
		{"STR_CRIT", &strCrit, 39, 0}, {"STR_CRIT", &strCrit, 40, 1}, {"STR_CRIT", &strCrit, 127, 9},
		{"DEX_HIT", &dexHit, 7, -3}, {"DEX_HIT", &dexHit, 18, 8},
		{"DEX_DMG", &dexDmg, 8, 2}, {"DEX_DMG", &dexDmg, 18, 6},
		{"STR_HIT", &strHit, 10, 6}, {"STR_DMG", &strDmg, 10, 3}, {"STR_DMG", &strDmg, 12, 4},
		{"DEX_HIT", &dexHit, 8, -2}, {"DEX_HIT", &dexHit, 20, 10}, {"DEX_DMG", &dexDmg, 9, 3}, {"DEX_DMG", &dexDmg, 12, 4},
		{"STR_CRIT", &strCrit, 50, 2}, {"DEX_CRIT", &dexCrit, 39, 0}, {"DEX_CRIT", &dexCrit, 40, 1}, {"DEX_CRIT", &dexCrit, 50, 2},
		{"INT_CRIT", &intCrit, 34, 0}, {"INT_CRIT", &intCrit, 35, 1}, {"INT_CRIT", &intCrit, 40, 2},
		{"INT_MAGIC_HIT", &intMagicHit, 22, 0}, {"INT_MAGIC_HIT", &intMagicHit, 23, 1}, {"INT_MAGIC_HIT", &intMagicHit, 26, 2},
	}
	for _, c := range cases {
		if got := c.tbl[c.stat]; got != c.want {
			t.Errorf("%s[%d]=%d，want %d", c.name, c.stat, got, c.want)
		}
	}
	if lookup(&strHit, -1) != strHit[0] || lookup(&strHit, 500) != strHit[maxIndex] {
		t.Error("超出範圍的索引要夾在表的兩端")
	}
	for stat, want := range map[int]int{24: 0, 25: 1, 34: 1, 35: 2, 44: 2, 45: 5, 99: 5} {
		if got := pureStatBonus(stat); got != want {
			t.Errorf("pureStatBonus(%d)=%d，want %d", stat, got, want)
		}
	}
}

func TestACDefenseByClass(t *testing.T) {
	for class, want := range map[int]int{0: 6, 1: 15, 2: 10, 3: 6, 4: 10, 5: 10, 6: 7, 7: 0, -1: 0} {
		if got := ACDefenseMax(class, 30); got != want {
			t.Errorf("職業 %d 的 AC 防禦上限=%d，want %d", class, got, want)
		}
	}
	if ACDefense(1, 10) != 0 {
		t.Error("AC 10 沒有 AC 防禦")
	}
	// 騎士 AC -20 → 正規化 30 → 上限 15，結果落在 [1, 15]（max(1, 15/8)=1 起跳）。
	for range 2000 {
		if d := ACDefense(1, -20); d < 1 || d > 15 {
			t.Fatalf("騎士 AC -20 的防禦值 %d 超出 [1, 15]", d)
		}
	}
	if MagicLevel(3, 52) != 13 || MagicLevel(1, 99) != 1 || MagicLevel(0, 0) != 0 {
		t.Error("魔法等級計算錯誤")
	}
}

// hitOnly 重複攻擊直到命中為止（d20 擲 1 必定落空），回傳命中的結果。
func hitOnly(t *testing.T, attack func() CombatResult) CombatResult {
	t.Helper()
	for range 1000 {
		if r := attack(); r.IsHit {
			return r
		}
	}
	t.Fatal("1000 次攻擊都沒有命中")
	return CombatResult{}
}

func TestRollHitFumbleAndCritical(t *testing.T) {
	// d20 擲 1 必定落空（fumble）、擲 20 必定命中（critical），與命中值無關。
	rand.Seed(3)
	const n = 20000
	miss, hit := 0, 0
	for range n {
		if !rollHit(500, -100) {
			miss++
		}
		if rollHit(-500, 100) {
			hit++
		}
	}
	if miss < n*4/100 || miss > n*6/100 {
		t.Fatalf("命中值極高時只有擲 1 會落空（約 5%%），got %d/%d", miss, n)
	}
	if hit < n*4/100 || hit > n*6/100 {
		t.Fatalf("命中值極低時只有擲 20 會命中（約 5%%），got %d/%d", hit, n)
	}
}

func TestMeleeCriticalDoublesWeaponDamage(t *testing.T) {
	rand.Seed(1)
	ctx := CombatContext{AttackerLevel: 99, AttackerSTR: 127, AttackerBaseSTR: 50, AttackerWeapon: 10, AttackerHitMod: 500, TargetAC: 10, TargetClassType: -1}
	normalMax := 10 + strDmg[127] + 5
	crit := 0
	const n = 20000
	for range n {
		r := hitOnly(t, func() CombatResult { return MeleeAttack(ctx) })
		if r.Damage > normalMax {
			if r.Damage != 20+strDmg[127]+5 {
				t.Fatalf("暴擊傷害應為武器最大值兩倍：%d", r.Damage)
			}
			crit++
		}
	}
	// STR 127 暴擊率 9%，原始 STR 50 再 +1 → 10%。
	if crit < n*8/100 || crit > n*12/100 {
		t.Fatalf("暴擊次數 %d 不在 10%% 附近", crit)
	}

	ctx.AttackerSTR, ctx.AttackerBaseSTR = 10, 10
	for range 2000 {
		if d := MeleeAttack(ctx).Damage; d > 10+strDmg[10] {
			t.Fatalf("STR 10 沒有暴擊，傷害 %d 超過一般上限", d)
		}
	}
}

func TestMeleeFistAndMinimumDamage(t *testing.T) {
	ctx := CombatContext{AttackerLevel: 99, AttackerSTR: 10, AttackerHitMod: 500, AttackerDmgMod: -100, TargetAC: 10, TargetClassType: -1}
	for range 500 {
		if r := hitOnly(t, func() CombatResult { return MeleeAttack(ctx) }); r.Damage != 1 {
			t.Fatalf("命中後傷害至少 1：%+v", r)
		}
		if r := MeleeAttack(ctx); !r.IsHit && r.Damage != 0 {
			t.Fatalf("沒命中傷害為 0：%+v", r)
		}
	}
	ctx.AttackerDmgMod = 0
	for range 500 {
		if d := hitOnly(t, func() CombatResult { return MeleeAttack(ctx) }).Damage; d < 1+strDmg[10] || d > 4+strDmg[10] {
			t.Fatalf("空手以 1d4 計算：%d", d)
		}
	}
	// 打玩家時扣 AC 防禦；騎士 AC -100 會把傷害扣到只剩 1。
	ctx.TargetClassType, ctx.TargetAC = 1, -100
	for range 500 {
		if d := hitOnly(t, func() CombatResult { return MeleeAttack(ctx) }).Damage; d != 1 {
			t.Fatalf("扣 AC 防禦後傷害仍至少 1：%d", d)
		}
	}
}

func TestRangedCriticalAndEvasion(t *testing.T) {
	rand.Seed(2)
	ctx := RangedCombatContext{AttackerLevel: 99, AttackerDEX: 127, AttackerBaseDEX: 50, AttackerBowDmg: 10, AttackerBowHitMod: 500, TargetAC: 10, TargetClassType: -1}
	maxSeen := 0
	for range 5000 {
		maxSeen = max(maxSeen, RangedAttack(ctx).Damage)
	}
	if want := 10 + dexDmg[127] + 5; maxSeen != want {
		t.Fatalf("遠程暴擊取弓的最大傷害，最高傷害應為 %d，got %d", want, maxSeen)
	}

	ctx.TargetDodge = 3000
	for range 500 {
		if RangedAttack(ctx).IsHit {
			t.Fatal("ER 3000 應全部閃避")
		}
	}

	ctx.TargetDodge = 0
}

// 沒有弓傷害（0 或負數）時視為 1。舊 Lua 在這裡 math.random(1, 0) 出錯，橋接層退回「命中、傷害 1」
// 而且不看目標 AC 與屬性加成；Go 版修正為照一般公式算，弓傷害當 1。
func TestRangedWithoutBowDamageCountsAsOne(t *testing.T) {
	for _, bow := range []int{0, -5} {
		ctx := RangedCombatContext{AttackerLevel: 99, AttackerDEX: 18, AttackerBowDmg: bow, AttackerBowHitMod: 500, TargetAC: 10, TargetClassType: -1}
		want := 1 + dexDmg[18]
		for range 200 {
			if r := hitOnly(t, func() CombatResult { return RangedAttack(ctx) }); r.Damage != want {
				t.Fatalf("弓傷害 %d 應當 1 計算，傷害 %d want %d", bow, r.Damage, want)
			}
		}
	}
}

func TestNpcAttacks(t *testing.T) {
	ctx := CombatContext{AttackerLevel: 99, AttackerSTR: 18, AttackerDEX: 18, AttackerHitMod: 500, TargetAC: 10}
	for range 500 {
		if r := hitOnly(t, func() CombatResult { return NpcMelee(ctx) }); r.Damage < 1+strDmg[18] || r.Damage > 4+strDmg[18] {
			t.Fatalf("怪物空手近戰 1d4 + STR 傷害：%+v", r)
		}
		if r := hitOnly(t, func() CombatResult { return NpcRanged(ctx) }); r.Damage < 1+dexDmg[18] || r.Damage > 4+dexDmg[18] {
			t.Fatalf("怪物遠程 1d4 + DEX 傷害：%+v", r)
		}
	}
	ctx.AttackerDmgMod = -100
	if r := hitOnly(t, func() CombatResult { return NpcMelee(ctx) }); r.Damage != 1 {
		t.Fatalf("怪物近戰命中後至少 1：%+v", r)
	}
	ctx.TargetDodge = 3000
	for range 200 {
		if NpcRanged(ctx).IsHit {
			t.Fatal("怪物遠程也要受 ER 閃避")
		}
	}
}
