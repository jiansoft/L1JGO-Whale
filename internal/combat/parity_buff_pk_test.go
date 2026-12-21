package combat

import (
	"reflect"
	"testing"

	lua "github.com/yuin/gopher-lua"
)

func lInt(t *lua.LTable, key string) int { return int(lua.LVAsNumber(t.RawGetString(key))) }

// legacyBuffEffect 照舊橋接層（Engine.GetBuffEffect）解讀 get_buff_effect 的回傳值。
func legacyBuffEffect(L *lua.LState, skillID, level int) *BuffEffect {
	rt, ok := callLegacy(L, "get_buff_effect", lua.LNumber(skillID), lua.LNumber(level)).(*lua.LTable)
	if !ok {
		return nil
	}
	eff := &BuffEffect{
		AC: lInt(rt, "ac"), Str: lInt(rt, "str"), Dex: lInt(rt, "dex"), Con: lInt(rt, "con"),
		Wis: lInt(rt, "wis"), Intel: lInt(rt, "intel"), Cha: lInt(rt, "cha"),
		MaxHP: lInt(rt, "max_hp"), MaxMP: lInt(rt, "max_mp"), HitMod: lInt(rt, "hit_mod"), DmgMod: lInt(rt, "dmg_mod"),
		SP: lInt(rt, "sp"), MR: lInt(rt, "mr"), HPR: lInt(rt, "hpr"), MPR: lInt(rt, "mpr"),
		BowHit: lInt(rt, "bow_hit"), BowDmg: lInt(rt, "bow_dmg"), WeightPct: lInt(rt, "weight_pct"), Dodge: lInt(rt, "dodge"),
		RegistSustain: lInt(rt, "regist_sustain"), RegistFreeze: lInt(rt, "regist_freeze"),
		RegistStun: lInt(rt, "regist_stun"), RegistStone: lInt(rt, "regist_stone"),
		RegistBlind: lInt(rt, "regist_blind"), RegistSleep: lInt(rt, "regist_sleep"),
		MagicCritical: lInt(rt, "magic_critical"),
		FireRes:       lInt(rt, "fire_res"), WaterRes: lInt(rt, "water_res"), WindRes: lInt(rt, "wind_res"), EarthRes: lInt(rt, "earth_res"),
		MoveSpeed: lInt(rt, "move_speed"), BraveSpeed: lInt(rt, "brave_speed"),
		Invisible: rt.RawGetString("invisible") == lua.LTrue,
		Paralyzed: rt.RawGetString("paralyzed") == lua.LTrue,
		Sleeped:   rt.RawGetString("sleeped") == lua.LTrue,
	}
	if exc, ok := rt.RawGetString("exclusions").(*lua.LTable); ok {
		exc.ForEach(func(_, v lua.LValue) { eff.Exclusions = append(eff.Exclusions, int(lua.LVAsNumber(v))) })
	}
	return eff
}

func TestParityBuffEffects(t *testing.T) {
	L := legacyLua(t)
	defined := 0
	for id := -1; id <= 7000; id++ {
		for _, lv := range []int{-7, 0, 1, 4, 5, 9, 49, 50, 52, 99, 120} {
			want := legacyBuffEffect(L, id, lv)
			got := BuffEffectFor(id, lv)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("get_buff_effect(%d,%d)：\nGo =%+v\nLua=%+v", id, lv, got, want)
			}
			if lv == 1 && got != nil {
				defined++
			}
		}
		want := callLegacy(L, "is_non_cancellable", lua.LNumber(id)) == lua.LTrue
		if got := IsNonCancellable(id); got != want {
			t.Fatalf("is_non_cancellable(%d)：Go=%v Lua=%v", id, got, want)
		}
	}
	if defined != len(buffDefs) {
		t.Fatalf("Go 定義 %d 個 buff，Lua 比對到 %d 個", len(buffDefs), defined)
	}
}

func TestBuffEffectReturnsIndependentCopy(t *testing.T) {
	a := BuffEffectFor(6683, 1)
	a.Exclusions[0] = -1
	a.DmgMod = 99
	b := BuffEffectFor(6684, 1)
	if b.Exclusions[0] != 6683 || BuffEffectFor(6683, 1).DmgMod != 2 {
		t.Fatal("回傳值被改動不可影響定義表與共用的龍之眼互斥清單")
	}
}

func TestParityPK(t *testing.T) {
	L := legacyLua(t)
	timers, ok := callLegacy(L, "get_pk_timers").(*lua.LTable)
	if !ok || (PKTimers{lInt(timers, "pink_name_ticks"), lInt(timers, "wanted_ticks")}) != PKTimersValue() {
		t.Fatalf("PK 計時與 Lua 不同：%+v", PKTimersValue())
	}
	th, ok := callLegacy(L, "get_pk_thresholds").(*lua.LTable)
	if !ok || (PKThresholds{int32(lInt(th, "warning")), int32(lInt(th, "punish"))}) != PKThresholdsValue() {
		t.Fatalf("PK 門檻與 Lua 不同：%+v", PKThresholdsValue())
	}

	in := newInputs()
	for i := range parityCases {
		level := in.between(-5, 130)
		lawful := int32(in.between(-32768, 32767))
		tbl := luaFields(L, map[string]int{"killer_level": level, "killer_lawful": int(lawful)})
		var want PKLawfulResult
		if rt, ok := callLegacy(L, "calc_pk_lawful_penalty", tbl).(*lua.LTable); ok {
			want = PKLawfulResult{NewLawful: int32(lua.LVAsNumber(rt.RawGetString("new_lawful")))}
		} else {
			want = PKLawfulResult{NewLawful: lawful - 1000}
		}
		if got := PKLawfulPenalty(level, lawful); got != want {
			t.Fatalf("calc_pk_lawful_penalty(%d,%d)：Go=%+v Lua=%+v", level, lawful, got, want)
		}

		victim := int32(in.between(-32768, 32767))
		if i%2 == 0 {
			victim = int32(in.between(-32768, -1))
		}
		legacy := func() PKItemDropResult {
			rt, ok := callLegacy(L, "calc_pk_item_drop", luaFields(L, map[string]int{"victim_lawful": int(victim)})).(*lua.LTable)
			if !ok {
				return PKItemDropResult{}
			}
			return PKItemDropResult{ShouldDrop: rt.RawGetString("should_drop") == lua.LTrue, Count: lInt(rt, "count")}
		}
		l, g, ln, gn := sameRandomPath(int64(i), legacy, func() PKItemDropResult { return PKItemDrop(victim) })
		if l != g || ln != gn {
			t.Fatalf("calc_pk_item_drop(%d)：Go=%+v Lua=%+v 亂數序列相同=%v", victim, g, l, ln == gn)
		}
	}
}
