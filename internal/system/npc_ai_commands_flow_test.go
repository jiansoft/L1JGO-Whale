package system

import (
	"fmt"
	"testing"

	"github.com/l1jgo/server/internal/mobai"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// allCommands 讓 AI 一次回傳所有指令類型，參數故意指向不存在的資料。
func allCommands(mobai.AIContext) []mobai.AICommand {
	var out []mobai.AICommand
	add := func(typ string, edit ...func(*mobai.AICommand)) {
		c := mobai.AICommand{Type: typ, ActNo: 1, ActID: 1}
		for _, e := range edit {
			e(&c)
		}
		out = append(out, c)
	}
	for _, typ := range []string{"skill", "summon", "poly", "area_shock_stun", "area_silence", "area_cancellation",
		"area_weapon_break", "area_potion_turn_to_damage", "area_pollute_water_wave", "area_heal_turn_to_damage",
		"area_wind_shackle", "area_debuff", "area_decay_potion", "area_poison", "spawn_effect", "area_curse_paralyze"} {
		add(typ)
	}
	add("skill", func(c *mobai.AICommand) { c.CompanionTargetID = 999999 })
	add("skill", func(c *mobai.AICommand) { c.ChangeTarget, c.SkillID = 2, 999999 })
	add("skill", func(c *mobai.AICommand) { c.ChangeTarget, c.SkillType, c.TriggerRange = 3, 1, 5 })
	add("skill", func(c *mobai.AICommand) { c.SkillID, c.SkillType = 999999, 2 })
	add("summon", func(c *mobai.AICommand) { c.SummonID, c.SummonMin, c.SummonMax = 999999, 1, 1 })
	add("area_poison", func(c *mobai.AICommand) { c.SummonID = 999999 })
	add("spawn_effect", func(c *mobai.AICommand) { c.SummonID = 999999 })
	add("area_debuff", func(c *mobai.AICommand) { c.SkillID = 999999 })
	for _, typ := range []string{"attack", "ranged_attack", "flee", "move_toward", "wander", "lose_aggro", "idle"} {
		add(typ, func(c *mobai.AICommand) { c.Dir = -1 })
	}
	return out
}

// 無論 NPC 能不能施法、目標是否還在，AI 回傳的任何指令都不可造成錯誤。
func TestNpcAIExecutesEveryCommandSafely(t *testing.T) {
	engine, err := scripting.NewEngine("", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	engine.SetNpcAI(allCommands)
	w := newFullWorld(t)
	w.deps.Scripting = engine
	p := w.player(t, 1, "誘餌")
	p.HP, p.MaxHP = 30000, 30000
	w.inField(t, p)

	mob := w.npc(t, 45008, p.X+1, p.Y)
	reset := func() {
		mob.HP, mob.Dead, mob.MapID = mob.MaxHP, false, p.MapID
		mob.AggroTarget, mob.AttackTimer, mob.MoveTimer = p.SessionID, 0, 0
		mob.WanderDist = 0
		p.HP, p.Dead = p.MaxHP, false
	}
	// 視線內、隔很遠看不到、沒有目標、地圖 93（禁止區域技能）
	reset()
	w.npcAI.Update(0)
	reset()
	mob.AggroTarget = 0
	w.npcAI.Update(0)
	reset()
	w.deps.World.UpdatePosition(p.SessionID, mob.X+60, mob.Y, mob.MapID, 0)
	w.npcAI.Update(0)
	reset()
	p.Dead = true
	w.npcAI.Update(0)

	// 移動與逃跑：目標在八個方向
	for _, d := range [][2]int32{{5, 0}, {-5, 0}, {0, 5}, {0, -5}, {4, 4}, {-4, -4}, {4, -4}, {-4, 4}, {0, 0}} {
		tx, ty := mob.X+d[0], mob.Y+d[1]
		npcMoveToward(w.deps.World, mob, tx, ty, w.deps.MapData)
		npcFleeFrom(w.deps.World, mob, tx, ty, w.deps.MapData)
		npcStepCandidatesToward(mob, tx, ty)
		npcMoveToward(w.deps.World, mob, mob.X+d[0], mob.Y+d[1], nil)
		npcFleeFrom(w.deps.World, mob, mob.X+d[0], mob.Y+d[1], nil)
	}
	for _, dir := range []int{-2, -1, 0, 4, 9} {
		mob.WanderDist = 0
		npcWander(w.deps.World, mob, dir, w.deps.MapData)
		npcWander(w.deps.World, mob, dir, w.deps.MapData)
	}

	// 攻速有下限，風之枷鎖再慢 25%
	cooldown := func(set func(*world.NpcInfo), speed int16, shackled bool) int {
		n := &world.NpcInfo{AtkSpeed: speed, AtkMagicSpeed: speed, SubMagicSpeed: speed}
		if shackled {
			n.AddDebuff(167, 100)
		}
		set(n)
		return max(n.AttackTimer, n.MoveTimer)
	}
	for name, set := range map[string]func(*world.NpcInfo){
		"攻擊": setNpcAtkCooldown, "魔法": setNpcAtkMagicCooldown, "副魔法": setNpcSubMagicCooldown,
	} {
		fast, slow := cooldown(set, 1, false), cooldown(set, 1600, false)
		if fast != 3 || slow != 8 || cooldown(set, 1600, true) != 10 || cooldown(set, 0, false) == 0 {
			t.Errorf("%s冷卻：fast=%d slow=%d shackled=%d", name, fast, slow, cooldown(set, 1600, true))
		}
	}
	if applyNpcMagicLeverageLikeJava(100, 0) < 0 || calcNpcHealingLikeJava(mob, nil, 0) != 0 {
		t.Error("倍率或治療量異常")
	}
	w.deps.World.UpdatePosition(p.SessionID, mob.X+1, mob.Y, mob.MapID, 0)
	p.Dead = false
	mob.MapID = 93
	for name, used := range map[string]bool{
		"silence": w.npcAI.executeNpcAreaSilenceLikeJava(mob, 1), "cancel": w.npcAI.executeNpcAreaCancellationLikeJava(mob, 1),
		"break": w.npcAI.executeNpcAreaWeaponBreakLikeJava(mob, 1), "summon": w.npcAI.executeNpcSummon(mob, 45008, 1, 1, 0),
		"poison": w.npcAI.executeNpcAreaPoisonLikeJava(mob, 45008, 1, 1), "curse": w.npcAI.executeNpcAreaCurseParalyzeLikeJava(mob, 1),
		"debuff": w.npcAI.executeNpcAreaDebuffLikeJava(mob, 66, 1, 1, 0), "decay": w.npcAI.executeNpcAreaDecayPotionLikeJava(mob, 1),
		"shackle": w.npcAI.executeNpcAreaWindShackleLikeJava(mob, 1, 1), "stun": w.npcAI.executeNpcAreaShockStun(mob, 1),
		"spawn":  w.npcAI.executeNpcSpawnEffectLikeJava(mob, 45008, 1, 1),
		"status": w.npcAI.executeNpcSpecialAreaStatusLikeJava(mob, 1, 1, 1, false),
	} {
		if used {
			t.Errorf("地圖 93 不可使用 %s", name)
		}
	}
}

// 每個技能與怪物技能表項目都走過各種怪物施法分支：目標在旁、隱身、帶屏障、重裝死亡邊緣，
// 不可 panic，玩家 HP 不可為負。
func TestNpcSkillExecutorsAcrossTargetStates(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	mob := w.npc(t, 45008, p.X+1, p.Y)
	friend := w.npc(t, 45008, p.X+2, p.Y)
	ai := w.npcAI
	all := w.deps.Skills.All()
	var ps panics
	for i, skill := range all {
		for state := range 6 {
			resetPlayer(p, int16((i+state)%7))
			p.HP, p.MaxHP, p.MP, p.MaxMP = 3000, 3000, 3000, 3000
			w.deps.World.UpdatePosition(p.SessionID, mob.X-1, mob.Y, mob.MapID, 0)
			give(t, w.deps, p, 20010, 1)
			switch state {
			case 1:
				p.Invisible, p.Sleeped, p.MR = true, true, 250
			case 2:
				p.AbsoluteBarrier = true
				p.AddBuff(activeBuff(31, 100))
			case 3:
				p.HP = 1
			case 4:
				p.Dead, p.HP = true, 0
			case 5:
				w.deps.World.UpdatePosition(p.SessionID, mob.X-30, mob.Y, mob.MapID, 0)
			}
			for _, n := range []*world.NpcInfo{mob, friend} {
				n.HP, n.MaxHP, n.MP, n.Dead, n.ActiveDebuffs = 50, 500, 500, false, nil
				n.AggroTarget = p.SessionID
			}
			label := fmt.Sprintf("怪物技能 %d 狀態 %d", skill.SkillID, state)
			id := int(skill.SkillID)
			ps.run(label, func() {
				ai.executeNpcSkill(mob, p, id, 1, 0, 0)
				ai.executeNpcSkill(mob, p, id, 0, int(skill.CastGfx), 30)
				ai.executeNpcSelfSkill(mob, id, 0, 10)
				ai.executeNpcCompanionSkillLikeJava(mob, friend, id, 0, 0)
				ai.executeNpcAreaDebuffLikeJava(mob, id, 8, 1, 0)
				ai.executeNpcPhysicalSkill(mob, p, 1, 0, 10+state, 2, state%3, state%4)
				ai.setNpcMobSkillTypeTwoCooldownLikeJava(mob, id)
			})
			checkVitals(t, label, p)
			w.drain()
		}
		if t.Failed() {
			break
		}
	}
	for state := range 3 {
		resetPlayer(p, 0)
		p.HP, p.MaxHP = 3000, 3000
		w.deps.World.UpdatePosition(p.SessionID, mob.X-1, mob.Y, mob.MapID, 0)
		sword := give(t, w.deps, p, 58, 1)
		w.deps.Equip.EquipWeapon(p.Session, p, sword, w.deps.Items.Get(58))
		p.AbsoluteBarrier = state == 1
		if state == 2 {
			p.AddBuff(activeBuff(64, 100))
			p.AddBuff(activeBuff(161, 100))
		}
		for range 20 {
			ps.run("範圍技能", func() {
				ai.executeNpcAreaShockStun(mob, 1)
				ai.executeNpcAreaSilenceLikeJava(mob, 0)
				ai.executeNpcAreaCancellationLikeJava(mob, 0)
				ai.executeNpcAreaWeaponBreakLikeJava(mob, 0)
				ai.executeNpcAreaPotionTurnToDamageLikeJava(mob, 0)
				ai.executeNpcAreaPolluteWaterWaveLikeJava(mob, 0)
				ai.executeNpcAreaHealTurnToDamageLikeJava(mob, 0)
				ai.executeNpcAreaWindShackleLikeJava(mob, 0, 1)
				ai.executeNpcAreaDecayPotionLikeJava(mob, 0)
				ai.executeNpcAreaPoisonLikeJava(mob, 45008, 0, 0)
				ai.executeNpcSpawnEffectLikeJava(mob, 45008, 0, 0)
				ai.executeNpcAreaCurseParalyzeLikeJava(mob, 0)
				ai.executeNpcPolyLikeJava(mob, 95, 1)
				ai.executeNpcSummon(mob, 45005, 20, 20, 1)
				ai.executeNpcKirtasBarrierLikeJava(mob, mobSkillKirtasBarrier1, nil)
				for range 40 {
					tickNpcKirtasBarrierLikeJava(mob)
				}
			})
			checkVitals(t, "範圍技能", p)
			w.drain()
		}
	}
	ps.report(t)
}
