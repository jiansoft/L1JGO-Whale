package combat

import (
	"testing"

	lua "github.com/yuin/gopher-lua"
)

// legacySkillDamage 照舊橋接層（Engine.CalcSkillDamage）打包並呼叫 calc_skill_damage。
func legacySkillDamage(L *lua.LState, ctx SkillDamageContext) SkillDamageResult {
	tbl := L.NewTable()
	tbl.RawSetString("skill", luaFields(L, map[string]int{
		"id": ctx.SkillID, "damage_value": ctx.DamageValue, "damage_dice": ctx.DamageDice,
		"damage_dice_count": ctx.DamageDiceCount, "skill_level": ctx.SkillLevel, "attr": ctx.Attr,
	}))
	trueSP := ctx.AttackerTrueSP
	if trueSP == 0 && ctx.AttackerMagicLevel != 0 {
		trueSP = ctx.AttackerMagicLevel
	}
	fullSP := ctx.AttackerFullSP
	if fullSP == 0 {
		fullSP = trueSP + ctx.AttackerSP
	}
	tbl.RawSetString("attacker", luaFields(L, map[string]int{
		"level": ctx.AttackerLevel, "str": ctx.AttackerSTR, "base_str": ctx.AttackerBaseSTR,
		"dex": ctx.AttackerDEX, "base_dex": ctx.AttackerBaseDEX, "intel": ctx.AttackerINT,
		"base_int": ctx.AttackerBaseINT, "wis": ctx.AttackerWIS, "sp": ctx.AttackerSP,
		"true_sp": trueSP, "full_sp": fullSP, "dmg_mod": ctx.AttackerDmgMod, "hit_mod": ctx.AttackerHitMod,
		"weapon_dmg": ctx.AttackerWeapon, "hp": ctx.AttackerHP, "max_hp": ctx.AttackerMaxHP,
		"magic_level": ctx.AttackerMagicLevel, "magic_critical": ctx.AttackerMagicCrit,
		"original_magic_hit": ctx.AttackerOriginalMagicHit,
	}))
	tbl.RawSetString("target", luaFields(L, map[string]int{
		"ac": ctx.TargetAC, "level": ctx.TargetLevel, "mr": ctx.TargetMR,
		"fire_res": ctx.TargetFireRes, "water_res": ctx.TargetWaterRes,
		"wind_res": ctx.TargetWindRes, "earth_res": ctx.TargetEarthRes, "mp": ctx.TargetMP,
	}))
	rt, ok := callLegacy(L, "calc_skill_damage", tbl).(*lua.LTable)
	if !ok {
		return SkillDamageResult{Damage: 1, HitCount: 1}
	}
	hitCount := int(lua.LVAsNumber(rt.RawGetString("hit_count")))
	if hitCount < 1 {
		hitCount = 1
	}
	return SkillDamageResult{
		Damage:   int(lua.LVAsNumber(rt.RawGetString("damage"))),
		DrainMP:  int(lua.LVAsNumber(rt.RawGetString("drain_mp"))),
		HitCount: hitCount,
	}
}

func TestParityIntTables(t *testing.T) {
	L := legacyLua(t)
	for name, tbl := range map[string]*[maxIndex + 1]int{"INT_CRIT": &intCrit, "INT_MAGIC_HIT": &intMagicHit} {
		for i := -5; i <= maxIndex+10; i++ {
			want := int(lua.LVAsNumber(callLegacy(L, "table_lookup", L.GetGlobal(name), lua.LNumber(i))))
			if got := lookup(tbl, i); got != want {
				t.Fatalf("%s[%d]：Go=%d Lua=%d", name, i, got, want)
			}
		}
	}
}

func TestParitySkillDamage(t *testing.T) {
	L := legacyLua(t)
	mrFixed := 0
	in := newInputs()
	skillIDs := []int{1, 4, 10, 17, 22, 25, 34, 38, 45, 46, 53, 58, 62, 74, 77, 108, 132, 184, 187, 192, 203, 207, 208, 218}
	for i := range parityCases * 2 {
		ctx := SkillDamageContext{
			SkillID:                  skillIDs[in.r.Intn(len(skillIDs))],
			DamageValue:              in.between(-5, 60),
			DamageDice:               in.between(-2, 20),
			DamageDiceCount:          in.between(-2, 8),
			SkillLevel:               in.between(0, 10),
			Attr:                     []int{0, 1, 2, 4, 8, 16, 3}[in.r.Intn(7)],
			AttackerLevel:            in.between(1, 99),
			AttackerSTR:              in.between(-5, 135),
			AttackerBaseSTR:          in.between(-3, 60),
			AttackerDEX:              in.between(-3, 135),
			AttackerBaseDEX:          in.between(-3, 60),
			AttackerINT:              in.between(-3, 135),
			AttackerBaseINT:          in.between(-3, 60),
			AttackerWIS:              in.between(0, 60),
			AttackerSP:               in.between(-10, 40),
			AttackerTrueSP:           in.between(-2, 20),
			AttackerFullSP:           in.between(-20, 60),
			AttackerDmgMod:           in.between(-30, 40),
			AttackerHitMod:           in.between(-20, 40),
			AttackerWeapon:           in.between(-2, 40),
			AttackerHP:               in.between(1, 2000),
			AttackerMaxHP:            in.between(1, 2000),
			AttackerMagicLevel:       in.between(-1, 13),
			AttackerMagicCrit:        in.between(-5, 30),
			AttackerOriginalMagicHit: in.between(-5, 10),
			TargetAC:                 in.between(-120, 15),
			TargetLevel:              in.between(1, 99),
			TargetMR:                 in.between(-20, 220),
			TargetFireRes:            in.between(-100, 100),
			TargetWaterRes:           in.between(-100, 100),
			TargetWindRes:            in.between(-100, 100),
			TargetEarthRes:           in.between(-100, 100),
			TargetMP:                 in.between(0, 500),
		}
		// 一部分用 0 觸發 true_sp/full_sp 的後備值與物理技能路徑。
		if i%5 == 0 {
			ctx.AttackerTrueSP, ctx.AttackerFullSP = 0, 0
		}
		if i%3 == 0 {
			ctx.DamageValue, ctx.DamageDice = 0, 0
		}
		l, g, ln, gn := sameRandomPath(int64(i),
			func() SkillDamageResult { return legacySkillDamage(L, ctx) },
			func() SkillDamageResult { return SkillDamage(ctx) })
		// MR 減傷：Go 改用整數百分比，只會比 Lua 的浮點結果多 0 或 1 點（見 TestApplyMRDefense）。
		diff := g.Damage - l.Damage
		if ctx.TargetMR > 0 && diff == 1 {
			l.Damage = g.Damage
			mrFixed++
		}
		if l != g || ln != gn {
			t.Fatalf("第 %d 筆 %+v：Go=%+v Lua=%+v 亂數序列相同=%v", i, ctx, g, l, ln == gn)
		}
	}
	if mrFixed == 0 {
		t.Fatal("測試輸入沒有涵蓋到浮點誤差的情況")
	}
}

func TestParityHealAndMRDefense(t *testing.T) {
	L := legacyLua(t)
	floatErrors := 0
	in := newInputs()
	for i := range parityCases {
		dv, dice, cnt := in.between(-5, 30), in.between(-2, 12), in.between(-1, 6)
		intel, lawful, leverage := in.between(-3, 70), in.between(-32768, 32767), in.between(-5, 40)
		l, g, ln, gn := sameRandomPath(int64(i),
			func() int {
				return int(lua.LVAsNumber(callLegacy(L, "calc_heal_amount",
					lua.LNumber(dv), lua.LNumber(dice), lua.LNumber(cnt), lua.LNumber(intel), lua.LNumber(lawful), lua.LNumber(leverage))))
			},
			func() int { return HealAmount(dv, dice, cnt, intel, lawful, leverage) })
		if l != g || ln != gn {
			t.Fatalf("calc_heal_amount(%d,%d,%d,%d,%d,%d)：Go=%d Lua=%d", dv, dice, cnt, intel, lawful, leverage, g, l)
		}

		dmg, mr, hit := in.between(-50, 3000), in.between(-20, 250), in.between(-20, 40)
		want := int(lua.LVAsNumber(callLegacy(L, "apply_mr_defense", lua.LNumber(dmg), lua.LNumber(mr), lua.LNumber(hit))))
		got := ApplyMRDefense(dmg, mr, hit)
		if got != want {
			// 只允許 Lua 的浮點誤差少算 1 點（精確值是整數時被浮點誤差往下取整）。
			if got-want != 1 || mr <= 0 {
				t.Fatalf("apply_mr_defense(%d,%d,%d)：Go=%d Lua=%d", dmg, mr, hit, got, want)
			}
			floatErrors++
		}
	}
	if floatErrors == 0 {
		t.Fatal("測試輸入沒有涵蓋到浮點誤差的情況")
	}
}
