package mobai

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	lua "github.com/yuin/gopher-lua"

	"github.com/l1jgo/server/internal/luaparity"
)

// luaCtx 組出與舊橋接程式（scripting.RunNpcAI）相同的 Lua 情境表。
func luaCtx(L *lua.LState, c AIContext) *lua.LTable {
	skills := L.NewTable()
	for i, sk := range c.Skills {
		skills.RawSetInt(i+1, luaparity.Table(L, map[string]any{
			"act_no": sk.ActNo, "skill_id": sk.SkillID, "mp_consume": sk.MpConsume, "trigger_random": sk.TriggerRandom,
			"trigger_hp": sk.TriggerHP, "trigger_companion_hp": sk.TriggerCompanionHP, "trigger_range": sk.TriggerRange,
			"trigger_count": sk.TriggerCount, "reuse_delay": sk.ReuseDelay, "target_dist": sk.TargetDist, "range": sk.Range,
			"area_width": sk.AreaWidth, "area_height": sk.AreaHeight, "act_id": sk.ActID, "gfx_id": sk.GfxID,
			"leverage": sk.Leverage, "type": sk.Type, "change_target": sk.ChangeTarget,
			"companion_target_id": int(sk.CompanionTargetID), "summon_id": int(sk.SummonID),
			"summon_min": sk.SummonMin, "summon_max": sk.SummonMax, "poly_id": int(sk.PolyID),
		}))
	}
	t := luaparity.Table(L, map[string]any{
		"npc_id": c.NpcID, "x": c.X, "y": c.Y, "map_id": c.MapID, "hp": c.HP, "max_hp": c.MaxHP, "mp": c.MP, "max_mp": c.MaxMP,
		"level": c.Level, "atk_dmg": c.AtkDmg, "atk_speed": c.AtkSpeed, "move_speed": c.MoveSpeed, "ranged": c.Ranged,
		"agro": c.Agro, "target_id": c.TargetID, "target_x": c.TargetX, "target_y": c.TargetY, "target_dist": c.TargetDist,
		"target_ac": c.TargetAC, "target_level": c.TargetLevel, "can_attack": c.CanAttack, "can_move": c.CanMove,
		"wander_dist": c.WanderDist, "spawn_dist": c.SpawnDist,
	})
	t.RawSetString("skills", skills)
	return t
}

// legacyRun 與舊 RunNpcAI 解析回傳值的方式相同。
func legacyRun(L *lua.LState, c AIContext) []AICommand {
	rt, ok := luaparity.Call(L, "npc_ai", luaCtx(L, c)).(*lua.LTable)
	if !ok {
		return nil
	}
	var cmds []AICommand
	rt.ForEach(func(_, v lua.LValue) {
		if row, ok := v.(*lua.LTable); ok {
			cmds = append(cmds, AICommand{
				Type: lua.LVAsString(row.RawGetString("type")), ActNo: luaparity.Int(row, "act_no"),
				SkillType: luaparity.Int(row, "skill_type"), SkillID: luaparity.Int(row, "skill_id"),
				ActID: luaparity.Int(row, "act_id"), GfxID: luaparity.Int(row, "gfx_id"), Leverage: luaparity.Int(row, "leverage"),
				Dir: luaparity.Int(row, "dir"), ChangeTarget: luaparity.Int(row, "change_target"),
				TriggerRange: luaparity.Int(row, "trigger_range"), ReuseDelay: luaparity.Int(row, "reuse_delay"),
				Range: luaparity.Int(row, "range"), AreaWidth: luaparity.Int(row, "area_width"),
				AreaHeight: luaparity.Int(row, "area_height"), CompanionTargetID: int32(luaparity.Int(row, "companion_target_id")),
				SummonID: int32(luaparity.Int(row, "summon_id")), SummonMin: luaparity.Int(row, "summon_min"),
				SummonMax: luaparity.Int(row, "summon_max"), PolyID: int32(luaparity.Int(row, "poly_id")),
			})
		}
	})
	return cmds
}

// pct 以 p% 的機率回傳 true。
func pct(in luaparity.Inputs, p int) bool { return in.Pick(100) < p }

func randomSkill(in luaparity.Inputs) MobSkillEntry {
	zeroOr := func(max int) int {
		if pct(in, 50) {
			return 0
		}
		return in.Between(1, max)
	}
	return MobSkillEntry{
		ActNo: in.Between(0, 9), SkillID: zeroOr(300), Type: in.Between(0, 18), MpConsume: zeroOr(60),
		TriggerRandom: in.Between(0, 100), TriggerHP: zeroOr(100), TriggerCompanionHP: zeroOr(100),
		TriggerRange: in.Between(-8, 8), TriggerCount: zeroOr(3), ReuseDelay: zeroOr(9000),
		TargetDist: in.Between(0, 12), Range: zeroOr(10), AreaWidth: zeroOr(5), AreaHeight: zeroOr(5),
		ActID: in.Between(0, 40), GfxID: zeroOr(9000), Leverage: zeroOr(30), ChangeTarget: in.Between(0, 3),
		CompanionTargetID: int32(zeroOr(1000)), SummonID: int32(zeroOr(9000)), SummonMin: zeroOr(3), SummonMax: zeroOr(6),
		PolyID: int32(zeroOr(9000)),
	}
}

func randomContext(in luaparity.Inputs) AIContext {
	c := AIContext{
		NpcID: in.Between(1, 9999), X: in.Between(32000, 34000), Y: in.Between(32000, 34000), MapID: in.Between(0, 100),
		MaxHP: in.Between(0, 5000), MaxMP: in.Between(0, 500), Level: in.Between(1, 120),
		AtkDmg: in.Between(0, 300), AtkSpeed: in.Pick(3) * 640, MoveSpeed: in.Pick(3) * 640,
		Ranged: in.Between(1, 12), Agro: pct(in, 50),
		TargetID: in.Between(-1, 5), TargetDist: in.Between(0, 22), TargetAC: in.Between(-50, 100), TargetLevel: in.Between(1, 99),
		CanAttack: pct(in, 70), CanMove: pct(in, 70), WanderDist: in.Between(0, 4), SpawnDist: in.Between(0, 40),
	}
	c.HP = in.Between(-20, c.MaxHP+20)
	c.MP = in.Between(0, c.MaxMP+10)
	for range in.Pick(5) {
		c.Skills = append(c.Skills, randomSkill(in))
	}
	return c
}

// fixedTriggerRandom 回傳一份把舊 Lua 的 trigger_random 比較方向改成 Java 做法的腳本目錄。
// 這是與舊 Lua 唯一刻意不同的地方，其餘邏輯與亂數順序都要完全一致。
func fixedTriggerRandom(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "legacy_lua", "default.lua"))
	if err != nil {
		t.Fatal(err)
	}
	old := "selected.trigger_random <= 0 or selected.trigger_random > math.random(100)"
	src := string(raw)
	if strings.Count(src, old) != 1 {
		t.Fatal("舊 Lua 找不到 trigger_random 判斷")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "default.lua"), []byte(strings.Replace(src, old, "selected.trigger_random < math.random(100)", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestParityRun(t *testing.T) {
	L := luaparity.Load(t, fixedTriggerRandom(t), "default.lua")
	in := luaparity.NewInputs()
	kinds := map[string]int{}
	for i := range 60000 {
		c := randomContext(in)
		l, g, ln, gn := luaparity.SameRandom(int64(i),
			func() []AICommand { return legacyRun(L, c) },
			func() []AICommand { return Run(c) })
		if !reflect.DeepEqual(l, g) || ln != gn {
			t.Fatalf("第 %d 筆 %+v\nGo =%+v\nLua=%+v\n亂數序列相同=%v", i, c, g, l, ln == gn)
		}
		for _, cmd := range g {
			kinds[cmd.Type]++
		}
	}
	// 確認隨機輸入真的涵蓋到每一種動作
	for _, k := range []string{"attack", "ranged_attack", "skill", "move_toward", "wander", "lose_aggro", "idle", "flee",
		"summon", "poly", "area_shock_stun", "area_cancellation", "area_weapon_break", "area_potion_turn_to_damage",
		"area_pollute_water_wave", "area_heal_turn_to_damage", "area_silence", "area_decay_potion", "area_wind_shackle",
		"area_debuff", "area_poison", "spawn_effect", "area_curse_paralyze"} {
		if kinds[k] == 0 {
			t.Errorf("隨機輸入沒有產生 %s", k)
		}
	}
}
