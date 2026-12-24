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

func TestParityStatTables(t *testing.T) {
	L := legacyLua(t)
	tables := map[string]*[maxIndex + 1]int{
		"STR_HIT": &strHit, "STR_DMG": &strDmg, "STR_CRIT": &strCrit,
		"DEX_HIT": &dexHit, "DEX_DMG": &dexDmg, "DEX_CRIT": &dexCrit,
	}
	for name, tbl := range tables {
		for i := -5; i <= maxIndex+10; i++ {
			want := int(lua.LVAsNumber(callLegacy(L, "table_lookup", L.GetGlobal(name), lua.LNumber(i))))
			if got := lookup(tbl, i); got != want {
				t.Fatalf("%s[%d]：Go=%d Lua=%d", name, i, got, want)
			}
		}
	}
	for s := -5; s <= 130; s++ {
		want := int(lua.LVAsNumber(callLegacy(L, "pure_stat_bonus", lua.LNumber(s))))
		if got := pureStatBonus(s); got != want {
			t.Fatalf("pure_stat_bonus(%d)：Go=%d Lua=%d", s, got, want)
		}
	}
}

func TestParityClassFeature(t *testing.T) {
	L := legacyLua(t)
	for class := -1; class <= 8; class++ {
		for v := -20; v <= 150; v++ {
			want := int(lua.LVAsNumber(callLegacy(L, "get_ac_defense_max", lua.LNumber(class), lua.LNumber(v))))
			if got := ACDefenseMax(class, v); got != want {
				t.Fatalf("get_ac_defense_max(%d,%d)：Go=%d Lua=%d", class, v, got, want)
			}
			want = int(lua.LVAsNumber(callLegacy(L, "get_magic_level", lua.LNumber(class), lua.LNumber(v))))
			// 法師與幻術士已刻意改成 l1j-tw 的係數，見 TestMagicLevel。
			if got := MagicLevel(class, v); got != want && class != 3 && class != 6 {
				t.Fatalf("get_magic_level(%d,%d)：Go=%d Lua=%d", class, v, got, want)
			}
			for seed := int64(0); seed < 3; seed++ {
				l, g, ln, gn := sameRandomPath(seed*1000+int64(v),
					func() int {
						return int(lua.LVAsNumber(callLegacy(L, "calc_ac_defense", lua.LNumber(class), lua.LNumber(v-130))))
					},
					func() int { return ACDefense(class, v-130) })
				if l != g || ln != gn {
					t.Fatalf("calc_ac_defense(%d,%d)：Go=%d Lua=%d（亂數序列 %v）", class, v-130, g, l, ln == gn)
				}
			}
		}
	}
}

func randomCombatContext(in inputs) CombatContext {
	return CombatContext{
		AttackerLevel:   in.between(1, 99),
		AttackerSTR:     in.between(-3, 135),
		AttackerBaseSTR: in.between(-3, 60),
		AttackerDEX:     in.between(-3, 135),
		AttackerWeapon:  in.between(-2, 40),
		AttackerHitMod:  in.between(-20, 40),
		AttackerDmgMod:  in.between(-30, 40),
		TargetAC:        in.between(-120, 15),
		TargetLevel:     in.between(1, 99),
		TargetMR:        in.between(0, 150),
		TargetClassType: in.between(-1, 7),
		TargetDodge:     in.between(-10, 3100),
	}
}

func TestParityMeleeAttack(t *testing.T) {
	L := legacyLua(t)
	in := newInputs()
	for i := range parityCases {
		ctx := randomCombatContext(in)
		legacy := func() CombatResult {
			tbl := L.NewTable()
			tbl.RawSetString("attacker", luaFields(L, map[string]int{
				"level": ctx.AttackerLevel, "str": ctx.AttackerSTR, "base_str": ctx.AttackerBaseSTR,
				"dex": ctx.AttackerDEX, "weapon_dmg": ctx.AttackerWeapon,
				"hit_mod": ctx.AttackerHitMod, "dmg_mod": ctx.AttackerDmgMod,
			}))
			tbl.RawSetString("target", luaFields(L, map[string]int{
				"ac": ctx.TargetAC, "level": ctx.TargetLevel, "mr": ctx.TargetMR,
				"class_type": ctx.TargetClassType, "dodge": ctx.TargetDodge,
			}))
			return legacyCombat(callLegacy(L, "calc_melee_attack", tbl))
		}
		l, g, ln, gn := sameRandomPath(int64(i), legacy, func() CombatResult { return MeleeAttack(ctx) })
		if l != g || ln != gn {
			t.Fatalf("第 %d 筆 %+v：Go=%+v Lua=%+v 亂數序列相同=%v", i, ctx, g, l, ln == gn)
		}
	}
}

func TestParityRangedAttack(t *testing.T) {
	L := legacyLua(t)
	in := newInputs()
	for i := range parityCases {
		ctx := RangedCombatContext{
			AttackerLevel:     in.between(1, 99),
			AttackerSTR:       in.between(-3, 135),
			AttackerDEX:       in.between(-3, 135),
			AttackerBaseDEX:   in.between(-3, 60),
			AttackerArrowDmg:  in.between(1, 30), // 0 以下沒有骰子，見 TestRangedArrowDamageLikeJava
			AttackerBowHitMod: in.between(-20, 40),
			AttackerBowDmgMod: in.between(-30, 40),
			TargetAC:          in.between(-120, 15),
			TargetLevel:       in.between(1, 99),
			TargetMR:          in.between(0, 150),
			TargetClassType:   in.between(-1, 7),
			TargetDodge:       in.between(-10, 3100),
		}
		legacy := func() CombatResult {
			tbl := L.NewTable()
			tbl.RawSetString("attacker", luaFields(L, map[string]int{
				"level": ctx.AttackerLevel, "str": ctx.AttackerSTR, "dex": ctx.AttackerDEX,
				"base_dex": ctx.AttackerBaseDEX,
				// 舊 Lua 把弓傷害當骰子上限、箭傷害另外相加；新規則（對齊 Java）只有箭矢骰，
				// 等價於舊公式的 bow_dmg = 箭傷害、arrow_dmg = 0，其餘（命中、暴擊、屬性、AC 防禦）逐筆一致。
				"bow_dmg": ctx.AttackerArrowDmg, "arrow_dmg": 0, "bow_hit_mod": ctx.AttackerBowHitMod,
				"bow_dmg_mod": ctx.AttackerBowDmgMod,
			}))
			tbl.RawSetString("target", luaFields(L, map[string]int{
				"ac": ctx.TargetAC, "level": ctx.TargetLevel, "mr": ctx.TargetMR,
				"class_type": ctx.TargetClassType, "dodge": ctx.TargetDodge,
			}))
			return legacyCombat(callLegacy(L, "calc_ranged_attack", tbl))
		}
		l, g, ln, gn := sameRandomPath(int64(i), legacy, func() CombatResult { return RangedAttack(ctx) })
		if l != g || ln != gn {
			t.Fatalf("第 %d 筆 %+v：Go=%+v Lua=%+v 亂數序列相同=%v", i, ctx, g, l, ln == gn)
		}
	}
}

func TestParityNpcAttacks(t *testing.T) {
	L := legacyLua(t)
	in := newInputs()
	for _, kind := range []struct {
		lua    string
		native func(CombatContext) CombatResult
	}{{"calc_npc_melee", NpcMelee}, {"calc_npc_ranged", NpcRanged}} {
		for i := range parityCases {
			ctx := randomCombatContext(in)
			legacy := func() CombatResult {
				tbl := L.NewTable()
				tbl.RawSetString("attacker", luaFields(L, map[string]int{
					"level": ctx.AttackerLevel, "str": ctx.AttackerSTR, "dex": ctx.AttackerDEX,
					"weapon_dmg": ctx.AttackerWeapon, "hit_mod": ctx.AttackerHitMod, "dmg_mod": ctx.AttackerDmgMod,
				}))
				tbl.RawSetString("target", luaFields(L, map[string]int{
					"ac": ctx.TargetAC, "level": ctx.TargetLevel, "mr": ctx.TargetMR, "dodge": ctx.TargetDodge,
				}))
				return legacyCombat(callLegacy(L, kind.lua, tbl))
			}
			l, g, ln, gn := sameRandomPath(int64(i), legacy, func() CombatResult { return kind.native(ctx) })
			if l != g || ln != gn {
				t.Fatalf("%s 第 %d 筆 %+v：Go=%+v Lua=%+v 亂數序列相同=%v", kind.lua, i, ctx, g, l, ln == gn)
			}
		}
	}
}
