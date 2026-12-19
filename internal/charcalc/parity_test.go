package charcalc

import (
	"testing"

	lua "github.com/yuin/gopher-lua"

	"github.com/l1jgo/server/internal/luaparity"
)

const cases = 20000

func legacy(t *testing.T) *lua.LState {
	return luaparity.Load(t, "testdata/legacy_lua", "levelup.lua", "creation.lua", "regen.lua")
}

func TestParityLevelUp(t *testing.T) {
	L := legacy(t)
	in := luaparity.NewInputs()
	for i := range cases {
		class, con, wis := in.Between(-2, 9), in.Between(-5, 60), in.Between(-5, 70)
		l, g, ln, gn := luaparity.SameRandom(int64(i),
			func() LevelUpResult {
				return LevelUpResult{
					HP: luaparity.CallInt(L, "calc_level_up_hp", class, con),
					MP: luaparity.CallInt(L, "calc_level_up_mp", class, wis),
				}
			},
			func() LevelUpResult { return LevelUp(class, con, wis) })
		if l != g || ln != gn {
			t.Fatalf("升級(%d,%d,%d)：Go=%+v Lua=%+v 亂數序列相同=%v", class, con, wis, g, l, ln == gn)
		}
	}
}

func TestParityCreation(t *testing.T) {
	L := legacy(t)
	for class := -2; class <= 9; class++ {
		var want *CharCreateData
		if rt, ok := luaparity.Call(L, "get_char_create_data", lua.LNumber(class)).(*lua.LTable); ok {
			want = &CharCreateData{
				BaseSTR: luaparity.Int(rt, "str"), BaseDEX: luaparity.Int(rt, "dex"), BaseCON: luaparity.Int(rt, "con"),
				BaseWIS: luaparity.Int(rt, "wis"), BaseCHA: luaparity.Int(rt, "cha"), BaseINT: luaparity.Int(rt, "intel"),
				BonusAmount: luaparity.Int(rt, "bonus"), BaseHP: luaparity.Int(rt, "base_hp"), BaseMP: luaparity.Int(rt, "base_mp"),
				MaleGFX: luaparity.Int(rt, "male_gfx"), FemaleGFX: luaparity.Int(rt, "female_gfx"),
			}
			if sp, ok := rt.RawGetString("initial_spells").(*lua.LTable); ok {
				sp.ForEach(func(_, v lua.LValue) { want.InitialSpells = append(want.InitialSpells, int(lua.LVAsNumber(v))) })
			}
		}
		got := CreateData(class)
		if (got == nil) != (want == nil) {
			t.Fatalf("職業 %d：Go=%v Lua=%v", class, got, want)
		}
		if got != nil && !equalCreate(*got, *want) {
			t.Fatalf("職業 %d：\nGo =%+v\nLua=%+v", class, *got, *want)
		}
		for v := -5; v <= 30; v++ {
			if g, l := InitHP(class, v), luaparity.CallInt(L, "calc_init_hp", class, v); g != l {
				t.Fatalf("calc_init_hp(%d,%d)：Go=%d Lua=%d", class, v, g, l)
			}
			if g, l := InitMP(class, v), luaparity.CallInt(L, "calc_init_mp", class, v); g != l {
				t.Fatalf("calc_init_mp(%d,%d)：Go=%d Lua=%d", class, v, g, l)
			}
		}
	}
}

// 比對時把 nil 與空切片視為相同（舊橋接層沒有初始魔法時就是 nil）。
func equalCreate(a, b CharCreateData) bool {
	if len(a.InitialSpells) != len(b.InitialSpells) {
		return false
	}
	for i := range a.InitialSpells {
		if a.InitialSpells[i] != b.InitialSpells[i] {
			return false
		}
	}
	a.InitialSpells, b.InitialSpells = nil, nil
	return a.BaseSTR == b.BaseSTR && a.BaseDEX == b.BaseDEX && a.BaseCON == b.BaseCON && a.BaseWIS == b.BaseWIS &&
		a.BaseCHA == b.BaseCHA && a.BaseINT == b.BaseINT && a.BonusAmount == b.BonusAmount && a.BaseHP == b.BaseHP &&
		a.BaseMP == b.BaseMP && a.MaleGFX == b.MaleGFX && a.FemaleGFX == b.FemaleGFX
}

func TestParityRegen(t *testing.T) {
	L := legacy(t)
	for class := -1; class <= 7; class++ {
		for level := -3; level <= 120; level++ {
			if g, l := HPRegenInterval(level, class), luaparity.CallInt(L, "get_hp_regen_interval", level, class); g != l {
				t.Fatalf("get_hp_regen_interval(%d,%d)：Go=%d Lua=%d", level, class, g, l)
			}
		}
	}
	in := luaparity.NewInputs()
	for i := range cases {
		hp := HPRegenContext{
			Level: in.Between(-2, 99), Con: in.Between(0, 60), HPR: in.Between(-20, 40), Food: in.Between(0, 12),
			WeightPct: in.Between(0, 242), HasExoticVitalize: in.Chance(3), HasAdditionalFire: in.Chance(3),
		}
		lh, gh, lnh, gnh := luaparity.SameRandom(int64(i),
			func() int {
				rt, ok := luaparity.Call(L, "calc_hp_regen_amount", luaparity.Table(L, map[string]any{
					"level": hp.Level, "con": hp.Con, "hpr": hp.HPR, "food": hp.Food, "weight_pct": hp.WeightPct,
					"has_exotic_vitalize": hp.HasExoticVitalize, "has_additional_fire": hp.HasAdditionalFire,
				})).(*lua.LTable)
				if !ok {
					return 1
				}
				return luaparity.Int(rt, "amount")
			},
			func() int { return HPRegenAmount(hp) })
		if lh != gh || lnh != gnh {
			t.Fatalf("HP 回復 %+v：Go=%d Lua=%d 亂數序列相同=%v", hp, gh, lh, lnh == gnh)
		}

		mp := MPRegenContext{
			Wis: in.Between(0, 40), MPR: in.Between(-20, 40), Food: in.Between(0, 12), WeightPct: in.Between(0, 242),
			HasExoticVitalize: in.Chance(3), HasAdditionalFire: in.Chance(3), HasBluePotion: in.Chance(2),
		}
		lm, gm, lnm, gnm := luaparity.SameRandom(int64(i),
			func() int {
				rt, ok := luaparity.Call(L, "calc_mp_regen_amount", luaparity.Table(L, map[string]any{
					"wis": mp.Wis, "mpr": mp.MPR, "food": mp.Food, "weight_pct": mp.WeightPct,
					"has_exotic_vitalize": mp.HasExoticVitalize, "has_additional_fire": mp.HasAdditionalFire,
					"has_blue_potion": mp.HasBluePotion,
				})).(*lua.LTable)
				if !ok {
					return 1
				}
				return luaparity.Int(rt, "amount")
			},
			func() int { return MPRegenAmount(mp) })
		if lm != gm || lnm != gnm {
			t.Fatalf("MP 回復 %+v：Go=%d Lua=%d 亂數序列相同=%v", mp, gm, lm, lnm == gnm)
		}
	}
}
