package combat

import (
	"math/rand"
	"testing"
)

func TestHealAmountUsesValuePlusMagicBonusAsDiceCount(t *testing.T) {
	// damage_value 2 + INT 18 的魔法加成 3 = 5 顆 1 面骰；damage_dice_count 不影響。
	if got := HealAmount(2, 1, 99, 18, 0, 10); got != 5 {
		t.Fatalf("治療量 got=%d want=5", got)
	}
	// 正義值 32768 → ×2；倍率 20 → ×2。
	if got := HealAmount(2, 1, 0, 18, 32768, 10); got != 10 {
		t.Fatalf("正義值放大 got=%d want=10", got)
	}
	if got := HealAmount(2, 1, 0, 18, 0, 20); got != 10 {
		t.Fatalf("倍率在正義值之後套用 got=%d want=10", got)
	}
	if got := HealAmount(2, 1, 0, 18, 0, 0); got != 5 {
		t.Fatalf("倍率 0 視為 10 got=%d", got)
	}
	// 魔法加成封頂 10：INT 60 與 INT 25 相同。
	if HealAmount(0, 1, 0, 60, 0, 10) != 10 || HealAmount(0, 1, 0, 25, 0, 10) != 10 {
		t.Fatal("魔法加成最多 10")
	}
	// INT 5 → -2，骰數不足時不治療。
	if got := HealAmount(1, 6, 0, 5, 0, 10); got != 0 {
		t.Fatalf("骰數 <= 0 不治療 got=%d", got)
	}
	if got := HealAmount(5, 0, 0, 18, 0, 10); got != 0 {
		t.Fatalf("骰面 0 不治療 got=%d", got)
	}
}

func TestApplyMRDefense(t *testing.T) {
	cases := []struct{ dmg, mr, hit, want int }{
		{100, 0, 0, 100},   // 無 MR
		{100, 50, 0, 75},   // 1 - 0.01*25
		{100, 50, 10, 80},  // 命中抵銷 MR
		{100, 150, 0, 45},  // 0.6 - 0.01*15：舊 Lua 的浮點誤差會算成 44，Go 用整數百分比得 45
		{200, 150, 0, 90},  // 同上，舊 Lua 得 89
		{100, 10, 30, 110}, // 命中高於 MR 反而增傷
		{100, 250, -400, 0},
	}
	for _, c := range cases {
		if got := ApplyMRDefense(c.dmg, c.mr, c.hit); got != c.want {
			t.Errorf("ApplyMRDefense(%d,%d,%d)=%d want %d", c.dmg, c.mr, c.hit, got, c.want)
		}
	}
}

func TestAttrResistance(t *testing.T) {
	ctx := SkillDamageContext{TargetEarthRes: 100, TargetFireRes: -50, TargetWaterRes: 10, TargetWindRes: 3}
	for attr, want := range map[int]float64{attrEarth: 1, attrFire: -0.5, attrWater: 3.0 / 32, attrWind: 0, 16: 0, 0: 0} {
		if got := AttrResistance(attr, ctx); got != want {
			t.Errorf("屬性 %d 減傷 %v want %v", attr, got, want)
		}
	}
}

// 武器的魔法加成要和骰子一起乘上係數；火抗 50 讓係數少一半，負火抗則增加傷害。
func TestMagicDamageWeaponBonusAndResistance(t *testing.T) {
	base := SkillDamageContext{DamageValue: 100, SkillLevel: 10, Attr: attrFire, AttackerINT: 12, AttackerBaseINT: 12}
	damage := func(change func(*SkillDamageContext)) int {
		ctx := base
		change(&ctx)
		return MagicDamage(ctx).Damage
	}
	for name, tt := range map[string]struct {
		change func(*SkillDamageContext)
		want   int
	}{
		"沒有加成":     {func(*SkillDamageContext) {}, 109}, // 係數 1 + 1*3/32
		"武器加成 100": {func(c *SkillDamageContext) { c.AttackerWeaponMagicDmg = 100 }, 218},
		"火抗 50":    {func(c *SkillDamageContext) { c.TargetFireRes = 50 }, 59},
		"火抗 -50":   {func(c *SkillDamageContext) { c.TargetFireRes = -50 }, 159},
		"水抗不影響火魔法": {func(c *SkillDamageContext) { c.TargetWaterRes = 50 }, 109},
	} {
		if got := damage(tt.change); got != tt.want {
			t.Errorf("%s：傷害 %d，應為 %d", name, got, tt.want)
		}
	}
}

func TestSkillDamageRouting(t *testing.T) {
	// 心靈破壞：吸 5 MP，傷害 = 總 SP × 3.8；總 SP 為 0 時以 魔法等級＋SP 代替。
	r := SkillDamage(SkillDamageContext{SkillID: skillMindBreak, AttackerFullSP: 10})
	if r != (SkillDamageResult{Damage: 38, DrainMP: 5, HitCount: 1}) {
		t.Fatalf("心靈破壞 %+v", r)
	}
	r = SkillDamage(SkillDamageContext{SkillID: skillMindBreak, AttackerMagicLevel: 4, AttackerSP: 6})
	if r.Damage != 38 {
		t.Fatalf("心靈破壞後備 SP %+v", r)
	}
	if r := SkillDamage(SkillDamageContext{SkillID: skillMindBreak, AttackerFullSP: -10}); r.Damage != 0 {
		t.Fatalf("心靈破壞傷害不為負 %+v", r)
	}
	// 疼痛的歡愉：由 Go 處理施法者狀態，公式只回 0。
	if r := SkillDamage(SkillDamageContext{SkillID: skillJoyOfPain, DamageValue: 50}); r != (SkillDamageResult{HitCount: 1}) {
		t.Fatalf("疼痛的歡愉 %+v", r)
	}
}

func TestMagicDamageFormula(t *testing.T) {
	// 無骰子、INT 12 SP 0 → 係數 1 + 1*3/32；50 × 1.09375 = 54。
	ctx := SkillDamageContext{SkillID: 4, DamageValue: 50, AttackerINT: 12, AttackerBaseINT: 12}
	if got := MagicDamage(ctx).Damage; got != 54 {
		t.Fatalf("基本魔法傷害 %d want 54", got)
	}
	// 火抗 200 → 係數 1 - 2 + ... < 0 → 0 → 最低 1。
	ctx.Attr, ctx.TargetFireRes = attrFire, 200
	if got := MagicDamage(ctx).Damage; got != 1 {
		t.Fatalf("係數 0 時傷害最低 1，got %d", got)
	}
	// 原始 INT 25 → 純屬性 +1 → 傷害 +2。
	ctx = SkillDamageContext{SkillID: 4, DamageValue: 50, AttackerINT: 12, AttackerBaseINT: 25}
	if got := MagicDamage(ctx).Damage; got != 56 {
		t.Fatalf("純 INT 加成 %d want 56", got)
	}
	// 1~6 級魔法才會暴擊：INT 127 暴擊率 19%，傷害 ×1.5。
	rand.Seed(5)
	ctx = SkillDamageContext{SkillID: 4, SkillLevel: 1, DamageValue: 100, AttackerINT: 127, AttackerBaseINT: 12}
	normal := MagicDamage(SkillDamageContext{SkillID: 4, SkillLevel: 7, DamageValue: 100, AttackerINT: 127, AttackerBaseINT: 12}).Damage
	crit := 0
	for range 5000 {
		d := MagicDamage(ctx).Damage
		if d != normal {
			if d != normal*3/2 {
				t.Fatalf("暴擊傷害應為 ×1.5：%d vs %d", d, normal)
			}
			crit++
		}
	}
	if crit < 5000*15/100 || crit > 5000*23/100 {
		t.Fatalf("暴擊率應約 18%%（random(1,100) < 19），got %d/5000", crit)
	}
	// 骰子：3d6 + 0 → INT 12 的係數 1.09375，結果在 [3, 19]。
	for range 500 {
		d := MagicDamage(SkillDamageContext{SkillID: 4, DamageDice: 6, DamageDiceCount: 3, AttackerINT: 12}).Damage
		if d < 3 || d > 19 {
			t.Fatalf("3d6 魔法傷害超出範圍：%d", d)
		}
	}
}

func TestPhysicalSkill(t *testing.T) {
	ctx := SkillDamageContext{SkillID: skillCriticalBlow, AttackerLevel: 60, AttackerSTR: 30, AttackerWeapon: 1, AttackerHitMod: 500, TargetAC: 10}
	for range 200 {
		r := SkillDamage(ctx)
		if r.Damage == 0 {
			continue // 擲 1 必定落空
		}
		// 1 + STR_DMG[30] + 純 STR 1 + 等級 60 + STR/3 10
		if want := 1 + strDmg[30] + 1 + 60 + 10; r.Damage != want {
			t.Fatalf("強力一擊 %d want %d", r.Damage, want)
		}
	}
	ctx.SkillID = skillBoneBreak
	for range 200 {
		if d := SkillDamage(ctx).Damage; d != 0 && d != 1+strDmg[30]+1+20 {
			t.Fatalf("骷髏毀壞 %d", d)
		}
	}
	ctx.SkillID, ctx.AttackerDmgMod, ctx.AttackerWeapon = 999, -500, 0
	for range 200 {
		if d := SkillDamage(ctx).Damage; d != 0 && d != 1 {
			t.Fatalf("物理技能命中後至少 1：%d", d)
		}
	}
	if floorDiv(-7, 3) != -3 || floorDiv(7, 3) != 2 || floorDiv(-6, 3) != -2 {
		t.Fatal("floorDiv 要向下取整")
	}
}

func TestAttrEnchantDamage(t *testing.T) {
	for _, tt := range []struct{ level, resist, want int }{
		{0, 0, 0}, {1, 0, 1}, {2, 0, 3}, {3, 0, 5},
		{1, -50, 1}, {2, -50, 4}, {3, -50, 7}, // 打到害怕的屬性
		{3, 50, 2}, {3, 100, 0}, {3, 200, 0},
	} {
		if got := AttrEnchantDamage(tt.level, tt.resist); got != tt.want {
			t.Errorf("%d 階、抗性 %d：%d，應為 %d", tt.level, tt.resist, got, tt.want)
		}
	}
}
