package combat

import (
	"reflect"
	"slices"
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

// retunedBuffs 是照 l1j-tw 改過、和舊 Lua 不同的輔助魔法，數值見 TestRetunedBuffs。
var retunedBuffs = []int{3, 12, 48, 52, 91, 101, 114, 115, 148, 149, 150, 151, 155, 156, 159, 163, 166, 168, 186, 204, 211, 214}

// 沒有列出的只改了互斥的對象。
func TestRetunedBuffs(t *testing.T) {
	for id, want := range map[int]BuffEffect{
		12: {DmgMod: 2}, 48: {DmgMod: 2, HitMod: 2}, 91: {}, 114: {HitMod: 5, BowHit: 5, MR: 20},
		155: {DmgMod: 4}, 159: {AC: -7}, 204: {DmgMod: 4, HitMod: 4, BowDmg: 4, BowHit: 4}, 211: {}, 214: {AC: -20},
	} {
		got := BuffEffectFor(id, 50)
		got.Exclusions = nil
		if !reflect.DeepEqual(*got, want) {
			t.Errorf("輔助魔法 %d：%+v", id, *got)
		}
	}
	// 互斥是雙向的：甲會取代乙，乙也會取代甲
	for id, def := range buffDefs {
		for _, other := range def.Exclusions {
			if peer, ok := buffDefs[other]; ok && !slices.Contains(peer.Exclusions, id) && slices.Contains(retunedBuffs, id) {
				t.Errorf("%d 會取代 %d，反過來卻不會", id, other)
			}
		}
	}
}

func TestParityBuffEffects(t *testing.T) {
	L := legacyLua(t)
	defined := 0
	for id := -1; id <= 7000; id++ {
		for _, lv := range []int{-7, 0, 1, 4, 5, 9, 49, 50, 52, 99, 120} {
			want := legacyBuffEffect(L, id, lv)
			got := BuffEffectFor(id, lv)
			if id == 90 || id == 111 || id == 160 { // 刻意不同：這三個只提高遠距離迴避，不算近距離迴避
				want.Dodge = 0
			}
			if !reflect.DeepEqual(got, want) && !slices.Contains(retunedBuffs, id) {
				t.Fatalf("get_buff_effect(%d,%d)：\nGo =%+v\nLua=%+v", id, lv, got, want)
			}
			if lv == 1 && got != nil {
				defined++
			}
		}
		want := callLegacy(L, "is_non_cancellable", lua.LNumber(id)) == lua.LTrue
		if id == 1005 { // 刻意不同：舊版沒有禁言
			want = true
		}
		if got := IsNonCancellable(id); got != want && id != 3052 {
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
	for range parityCases {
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
	}
}
