package mobai

import (
	"math/rand"
	"testing"
)

func only(t *testing.T, cmds []AICommand, want string) {
	t.Helper()
	if len(cmds) != 1 || cmds[0].Type != want {
		t.Fatalf("應只回傳 %s，實際 %+v", want, cmds)
	}
}

func fighter() AIContext {
	return AIContext{TargetID: 1, TargetDist: 1, Ranged: 1, AtkSpeed: 900, MoveSpeed: 640, Level: 30,
		CanAttack: true, CanMove: true, HP: 100, MaxHP: 100, MP: 50}
}

func TestNoTarget(t *testing.T) {
	rand.Seed(1)
	// 沒目標且能動：閒晃；還在走 → -1；離出生點太遠 → -2；否則 0~39
	only(t, Run(AIContext{CanMove: true}), "wander")
	if d := Run(AIContext{CanMove: true, WanderDist: 2})[0].Dir; d != -1 {
		t.Errorf("繼續目前方向 %d", d)
	}
	if d := Run(AIContext{CanMove: true, SpawnDist: 21})[0].Dir; d != -2 {
		t.Errorf("朝出生點 %d", d)
	}
	if d := Run(AIContext{CanMove: true, SpawnDist: 20})[0].Dir; d < 0 || d > 39 {
		t.Errorf("隨機方向 %d", d)
	}
	only(t, Run(AIContext{}), "idle")
	only(t, Run(AIContext{TargetID: 0, CanMove: false, CanAttack: true}), "idle")
}

func TestNonCombatNpcFlees(t *testing.T) {
	deer := AIContext{TargetID: 1, AtkSpeed: 0, MoveSpeed: 640, Level: 5, CanMove: true, TargetDist: 3}
	only(t, Run(deer), "flee")
	deer.CanMove = false
	only(t, Run(deer), "idle")
	deer.TargetDist = 18
	only(t, Run(deer), "lose_aggro")
	// 等級超過 90 不算非戰鬥 NPC
	deer.Level, deer.TargetDist, deer.CanMove, deer.CanAttack = 91, 1, true, true
	only(t, Run(deer), "attack")
}

func TestMeleeAndRanged(t *testing.T) {
	c := fighter()
	only(t, Run(c), "attack")
	c.CanAttack = false
	only(t, Run(c), "idle") // 範圍內冷卻中：站著等，不移動

	c = fighter()
	c.TargetDist = 16
	only(t, Run(c), "lose_aggro")

	c = fighter()
	c.TargetDist = 5
	only(t, Run(c), "move_toward") // 範圍外追擊
	c.CanMove = false
	only(t, Run(c), "idle")

	c = fighter()
	c.Ranged, c.TargetDist = 6, 4
	only(t, Run(c), "ranged_attack")
	c.TargetDist = 1
	only(t, Run(c), "attack") // 遠程怪物貼身仍用近戰
	c.TargetDist = 7
	only(t, Run(c), "move_toward")
}

// 單一技能、必定觸發的情境：TriggerRandom 是百分比，100 一定通過。
func withSkill(sk MobSkillEntry) AIContext {
	c := fighter()
	sk.TriggerRandom = 100
	c.Skills = []MobSkillEntry{sk}
	return c
}

func TestSkillTriggers(t *testing.T) {
	rand.Seed(2)
	usable := MobSkillEntry{TriggerCount: 1, Type: 2, SkillID: 7}
	only(t, Run(withSkill(usable)), "skill")

	// 沒有任何觸發條件：不可用
	none := MobSkillEntry{Type: 2}
	only(t, Run(withSkill(none)), "attack")

	// HP 門檻：HP% <= 門檻才用
	hp := MobSkillEntry{TriggerHP: 50, Type: 2}
	c := withSkill(hp)
	c.HP = 51
	only(t, Run(c), "attack")
	c.HP = 50
	only(t, Run(c), "skill")
	c.HP, c.MaxHP = -5, 100 // 負 HP 向下取整
	only(t, Run(c), "skill")
	c.MaxHP = 0 // 沒有最大 HP 視為 100%
	only(t, Run(c), "attack")

	// 同伴 HP 觸發
	only(t, Run(withSkill(MobSkillEntry{TriggerCompanionHP: 30, Type: 2})), "skill")

	// 距離：負值 = 不超過；正值 = 至少
	c = withSkill(MobSkillEntry{TriggerRange: -3, TargetDist: 3, Type: 2})
	only(t, Run(c), "skill")
	c = withSkill(MobSkillEntry{TriggerRange: -3, TargetDist: 4, Type: 2})
	only(t, Run(c), "attack")
	c = withSkill(MobSkillEntry{TriggerRange: 2, TargetDist: 2, Type: 2})
	only(t, Run(c), "skill")
	c = withSkill(MobSkillEntry{TriggerRange: 2, TargetDist: 1, Type: 2})
	only(t, Run(c), "attack")
	// 技能沒帶距離（0）又沒有同伴目標：改用怪物與目標的距離
	c = withSkill(MobSkillEntry{TriggerRange: 1, Type: 2})
	c.TargetDist = 1
	only(t, Run(c), "skill")
	c = withSkill(MobSkillEntry{TriggerRange: 1, CompanionTargetID: 9, Type: 2})
	only(t, Run(c), "attack") // 有同伴目標時 0 就是 0

	// MP 不足；範圍特殊技能不檢查 MP
	c = withSkill(MobSkillEntry{TriggerCount: 1, MpConsume: 60, Type: 2})
	only(t, Run(c), "attack")
	c = withSkill(MobSkillEntry{TriggerCount: 1, MpConsume: 60, Type: 5})
	only(t, Run(c), "area_shock_stun")
}

func TestSkillTriggerRandom(t *testing.T) {
	rand.Seed(3)
	sk := MobSkillEntry{TriggerCount: 1, Type: 2}
	c := fighter()
	c.Skills = []MobSkillEntry{sk}
	only(t, Run(c), "attack") // TriggerRandom 0：永不觸發
	const n = 20000
	hit := 0
	c.Skills[0].TriggerRandom = 25
	for range n {
		if Run(c)[0].Type == "skill" {
			hit++
		}
	}
	// Java：每個技能先擲 1~100，大於 TriggerRandom 就放棄。範圍內要先過 isSkillTrigger 再過 skillUse，
	// 兩次各約 25%，所以約 6%
	if r := float64(hit) / n; r < 0.04 || r > 0.085 {
		t.Errorf("範圍內 TriggerRandom 25 的觸發率 %.3f，應約 6%%", r)
	}
	// 範圍外只有 skillUse 一段，約 25%
	c.TargetDist = 5
	hit = 0
	for range n {
		if Run(c)[0].Type == "skill" {
			hit++
		}
	}
	if r := float64(hit) / n; r < 0.22 || r > 0.28 {
		t.Errorf("範圍外 TriggerRandom 25 的觸發率 %.3f，應約 25%%", r)
	}
	// 兩個技能時隨機挑一個
	c.Skills = []MobSkillEntry{{TriggerCount: 1, Type: 2, SkillID: 1, TriggerRandom: 100}, {TriggerCount: 1, Type: 2, SkillID: 2, TriggerRandom: 100}}
	seen := map[int]bool{}
	for range 200 {
		seen[Run(c)[0].SkillID] = true
	}
	if !seen[1] || !seen[2] {
		t.Errorf("兩個技能都應被選到：%v", seen)
	}
}

func TestBuildCommand(t *testing.T) {
	base := MobSkillEntry{ActNo: 3, ActID: 18, ReuseDelay: 5000, GfxID: 77, SkillID: 9, Leverage: 4, SummonID: 55, SummonMin: 1, SummonMax: 3, PolyID: 66}
	areas := map[int]string{5: "area_shock_stun", 6: "area_cancellation", 7: "area_weapon_break", 8: "area_potion_turn_to_damage",
		9: "area_pollute_water_wave", 10: "area_heal_turn_to_damage", 11: "area_silence", 12: "area_decay_potion", 17: "area_curse_paralyze"}
	for typ, name := range areas {
		sk := base
		sk.Type = typ
		if got := buildCommand(sk); got != (AICommand{Type: name, ActNo: 3, SkillType: typ, ActID: 18, ReuseDelay: 5000}) {
			t.Errorf("type %d：%+v", typ, got)
		}
	}
	sk := base
	sk.Type = 13
	if got := buildCommand(sk); got.Type != "area_wind_shackle" || got.GfxID != 77 {
		t.Errorf("type 13：%+v", got)
	}
	sk.Type = 14
	if got := buildCommand(sk); got.Type != "area_debuff" || got.SkillID != 9 || got.Leverage != 4 {
		t.Errorf("type 14：%+v", got)
	}
	sk.SkillID = 0
	if got := buildCommand(sk); got.Type != "skill" {
		t.Errorf("type 14 沒有 skill_id 退回一般技能：%+v", got)
	}
	for typ, name := range map[int]string{15: "area_poison", 16: "spawn_effect"} {
		sk = base
		sk.Type = typ
		if got := buildCommand(sk); got.Type != name || got.SummonID != 55 {
			t.Errorf("type %d：%+v", typ, got)
		}
		sk.SummonID = 0
		if got := buildCommand(sk); got.Type != "skill" {
			t.Errorf("type %d 沒有 summon_id 退回一般技能：%+v", typ, got)
		}
	}
	sk = base
	sk.Type = 3
	if got := buildCommand(sk); got.Type != "summon" || got.SummonMin != 1 || got.SummonMax != 3 {
		t.Errorf("type 3：%+v", got)
	}
	sk.SummonID = 0
	if got := buildCommand(sk); got.Type != "skill" {
		t.Errorf("type 3 沒有 summon_id：%+v", got)
	}
	sk = base
	sk.Type = 4
	if got := buildCommand(sk); got.Type != "poly" || got.PolyID != 66 {
		t.Errorf("type 4：%+v", got)
	}
	sk.PolyID = 0
	if got := buildCommand(sk); got.Type != "skill" {
		t.Errorf("type 4 沒有 poly_id：%+v", got)
	}
}

func TestFloorDiv(t *testing.T) {
	if floorDiv(-1, 100) != -1 || floorDiv(-100, 100) != -1 || floorDiv(199, 100) != 1 {
		t.Fatal("floorDiv 要向下取整")
	}
	if triggerDistanceLikeJava(0, 5) {
		t.Fatal("0 不觸發")
	}
}

// Java：召喚與群體變形不需要任何觸發條件就算可用；其他技能沒有條件不可用。
func TestSummonAndPolyNeedNoTriggerCondition(t *testing.T) {
	for _, sk := range []MobSkillEntry{{Type: 3, SummonID: 5}, {Type: 4, PolyID: 5}} {
		if got := Run(withSkill(sk))[0].Type; got == "attack" {
			t.Errorf("type %d 應直接可用，實際 %s", sk.Type, got)
		}
	}
	if got := Run(withSkill(MobSkillEntry{Type: 2}))[0].Type; got != "attack" {
		t.Errorf("沒有觸發條件的一般技能不可用：%s", got)
	}
}

// 範圍內先過 isSkillTrigger（任一技能通過）才進 skillUse；沒有技能時直接普通攻擊。
func TestInRangeTwoPhase(t *testing.T) {
	rand.Seed(5)
	c := withSkill(MobSkillEntry{TriggerCount: 1, Type: 2})
	if !anySkillTrigger(c) {
		t.Error("TriggerRandom 100 的可用技能應通過 isSkillTrigger")
	}
	c.Skills[0].TriggerRandom = 0
	if anySkillTrigger(c) {
		t.Error("TriggerRandom 0 永遠放棄")
	}
	only(t, Run(c), "attack")
	if anySkillTrigger(AIContext{}) {
		t.Error("沒有技能")
	}
}
