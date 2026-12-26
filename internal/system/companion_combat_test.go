package system

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
)

// 命中：d20 加命中值減一要大於防禦值，骰 1 一定失手、骰 20 一定命中；
// 傷害：骰子加力量一半加一與固定加成，乘上倍率再扣掉減傷（Java: L1Attack.calcNpcNpcHit、calcNpcNpcDamage）。
func TestNpcStrikeRollLikeJava(t *testing.T) {
	const rolls = 20000
	for _, tt := range []struct {
		name      string
		strike    npcStrike
		ac        int
		reduction int32
		leverage  int
		hitRate   float64
		low, high int32
	}{
		{"防禦值固定時的命中率", npcStrike{hit: 1, dice: 4, str: 10}, 0, 0, 0, 0.5, 6, 9},
		{"差距很大仍有骰 20", npcStrike{hit: 1, dice: 1}, -100, 0, 0, -1, 1, 1},
		{"必中仍有骰 1", npcStrike{hit: 100, dice: 10, str: 20, bonus: 5}, 10, 0, 0, 0.95, 16, 25},
		{"倍率", npcStrike{hit: 100, dice: 1, str: 18}, 10, 0, 25, 0.95, 25, 25},
		{"減傷", npcStrike{hit: 100, dice: 1, str: 18}, 10, 4, 0, 0.95, 6, 6},
		{"完全抵銷", npcStrike{hit: 100, dice: 1, str: 18}, 10, 50, 0, 0, 0, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			hits, low, high := 0, int32(1<<30), int32(0)
			for range rolls {
				if damage := tt.strike.roll(tt.ac, tt.reduction, tt.leverage); damage > 0 {
					hits++
					low, high = min(low, damage), max(high, damage)
				}
			}
			rate := float64(hits) / rolls
			if tt.hitRate >= 0 && (rate < tt.hitRate-0.03 || rate > tt.hitRate+0.03) {
				t.Errorf("命中率 %.3f，應為 %.2f", rate, tt.hitRate)
			}
			if rate >= 0.97 {
				t.Errorf("命中率 %.3f，骰 1 應失手", rate)
			}
			if hits > 0 && (low != tt.low || high != tt.high) {
				t.Errorf("傷害 %d～%d，應為 %d～%d", low, high, tt.low, tt.high)
			}
		})
	}
}

func TestStrikeValues(t *testing.T) {
	pet := &world.PetInfo{Level: 48, BaseLevel: 5, STR: 12, AddStr: 3, HitByWeapon: 5, DamageByWeapon: 2}
	if got, want := petStrike(pet), (npcStrike{hit: 53, dice: 5, str: 15, bonus: 5}); got != want {
		t.Errorf("寵物 %+v，應為 %+v", got, want)
	}
	sum := &world.SummonInfo{Level: 30, STR: 16, StrongerAtNight: true}
	if got, want := summonStrike(sum), (npcStrike{hit: 30, dice: 30, str: 16, night: true}); got != want {
		t.Errorf("召喚獸 %+v，應為 %+v", got, want)
	}
	mob := &world.NpcInfo{Level: 20, STR: 14, HitBonus: 4}
	if got, want := monsterStrike(mob), (npcStrike{hit: 24, dice: 20, str: 14}); got != want {
		t.Errorf("怪物 %+v，應為 %+v", got, want)
	}
	for _, tt := range []struct {
		millis int
		hasted bool
		want   int
	}{{0, false, defaultCompanionAttackTicks}, {200, false, minNpcAttackTicks}, {1600, false, 8}, {1600, true, 6}} {
		if got := companionAttackTicks(tt.millis, tt.hasted); got != tt.want {
			t.Errorf("攻擊間隔 %d 加速=%v：%d，應為 %d", tt.millis, tt.hasted, got, tt.want)
		}
	}
}

// companionField 是野外的主人、一隻不會主動攻擊的怪物，以及站在怪物旁邊的寵物。
type companionField struct {
	*fullWorld
	owner *world.PlayerInfo
	mob   *world.NpcInfo
	pet   *world.PetInfo
}

func newCompanionField(t *testing.T) *companionField {
	t.Helper()
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	mob := w.npc(t, 45005, p.X+3, p.Y)
	mob.Impl, mob.Agro, mob.Ranged, mob.Behavior = "L1Monster", false, 1, world.NpcBehavior{}
	mob.Level, mob.STR, mob.HP, mob.MaxHP = 60, 30, 100000, 100000
	mob.SpawnX, mob.SpawnY = mob.X, mob.Y
	pet := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, NpcID: highWolf, Level: 30, AC: 10, STR: 12,
		HP: 5000, MaxHP: 5000, Ranged: 1, AtkSpeed: 200, Status: world.PetStatusDefensive, X: p.X + 2, Y: p.Y, MapID: p.MapID}
	w.deps.World.AddPet(pet)
	return &companionField{fullWorld: w, owner: p, mob: mob, pet: pet}
}

func (f *companionField) addSummon(tamed bool) *world.SummonInfo {
	sum := &world.SummonInfo{ID: world.NextNpcID(), OwnerCharID: f.owner.CharID, NpcID: 45005, Level: 30, AC: 10, STR: 12,
		HP: 5000, MaxHP: 5000, Ranged: 1, AtkSpeed: 200, Tamed: tamed, Status: world.SummonDefensive, X: f.mob.X, Y: f.mob.Y + 1, MapID: f.owner.MapID}
	f.deps.World.AddSummon(sum)
	return sum
}

// act 讓怪物不等冷卻行動 n 次。
func (f *companionField) act(n int) {
	for range n {
		f.mob.AttackTimer, f.mob.MoveTimer = 0, 0
		f.npcAI.tickMonsterAI(f.mob)
		f.drain()
	}
}

func TestMonsterFightsCompanionNotMaster(t *testing.T) {
	f := newCompanionField(t)
	pet, mob, p := f.pet, f.mob, f.owner

	pet.AggroTarget = mob.ID
	strikeUntil(t, func() { f.compAI.petAttackTarget(pet) }, func() bool { return mob.HP < mob.MaxHP })
	if hate := mob.CompanionHate[pet.ID]; hate.Owner != p.CharID || hate.Hate != mob.MaxHP-mob.HP+mob.MaxHP/10 || len(mob.HateList) != 0 || mob.AggroTarget != 0 {
		t.Fatalf("仇恨 %+v 玩家仇恨 %v 目標 %d", hate, mob.HateList, mob.AggroTarget)
	}

	// 怪物打寵物，防禦態勢的寵物還手，主人沒事
	pet.AggroTarget = 0
	hp := p.HP
	f.act(20)
	if pet.HP >= pet.MaxHP || p.HP != hp || pet.AggroTarget != mob.ID {
		t.Fatalf("寵物 HP=%d 目標=%d，主人 HP %d → %d", pet.HP, pet.AggroTarget, hp, p.HP)
	}

	// 休息中的寵物不還手
	pet.AggroTarget, pet.Status = 0, world.PetStatusRest
	f.act(20)
	if pet.AggroTarget != 0 {
		t.Error("休息中的寵物不應還手")
	}

	// 玩家打得比較兇就換打玩家，打不過寵物時又換回來
	mob.CompanionHate[pet.ID] = world.CompanionHate{Owner: p.CharID, Hate: 500}
	AddHate(mob, p.SessionID, 100)
	if foe := f.npcAI.companionTarget(mob); foe == nil || foe.id != pet.ID {
		t.Error("寵物仇恨較高時應打寵物")
	}
	AddHate(mob, p.SessionID, 400)
	if f.npcAI.companionTarget(mob) != nil {
		t.Error("玩家仇恨追上時應打玩家")
	}

	// 不在同一個地方、太遠、死亡或不存在的都不能當目標
	ClearHateList(mob)
	mob.AggroTarget = 0
	addCompanionHate(mob, p.CharID, 424242, 900)
	addCompanionHate(mob, p.CharID, pet.ID, 10)
	for name, change := range map[string]func(*world.PetInfo){
		"地圖不同": func(c *world.PetInfo) { c.MapID = 0 },
		"副本不同": func(c *world.PetInfo) { c.ShowID = 9 },
		"太遠":   func(c *world.PetInfo) { c.X += companionChaseRange + 5 },
		"死亡":   func(c *world.PetInfo) { c.Dead = true },
	} {
		saved := *pet
		change(pet)
		if f.npcAI.companionTarget(mob) != nil {
			t.Errorf("%s不應當目標", name)
		}
		*pet = saved
	}
	if f.npcAI.companionTarget(mob) == nil {
		t.Error("條件都符合時應當目標")
	}
}

// 寵物也能打醒睡著的怪物；躲起來的怪物打不到。
func TestCompanionHitWakesMonster(t *testing.T) {
	f := newCompanionField(t)
	pet, mob, sum := f.pet, f.mob, f.addSummon(false)
	mob.Sleeped = true
	mob.AddDebuff(66, 100)
	pet.AggroTarget = mob.ID
	strikeUntil(t, func() { f.compAI.petAttackTarget(pet) }, func() bool { return mob.HP < mob.MaxHP })
	if mob.Sleeped || mob.HasDebuff(66) {
		t.Error("受傷的怪物應醒來")
	}

	mob.HiddenStatus = world.NpcHiddenSink
	pet.AggroTarget, sum.AggroTarget = mob.ID, mob.ID
	f.compAI.petAttackTarget(pet)
	f.compAI.summonAttackTarget(sum)
	f.compAI.petScanForTarget(pet)
	f.compAI.summonScanForTarget(sum)
	if pet.AggroTarget != 0 || sum.AggroTarget != 0 {
		t.Error("躲起來的怪物不能當目標")
	}
	mob.HiddenStatus = world.NpcHiddenNone
	f.compAI.petScanForTarget(pet)
	f.compAI.summonScanForTarget(sum)
	if pet.AggroTarget != mob.ID || sum.AggroTarget != mob.ID {
		t.Error("現身後應能找到怪物")
	}
}

func TestMonsterStopsAfterCompanionDies(t *testing.T) {
	f := newCompanionField(t)
	pet, mob, p := f.pet, f.mob, f.owner
	addCompanionHate(mob, p.CharID, pet.ID, 50)
	pet.HP, pet.Exp = 1, 1000
	hp := p.HP
	strikeUntil(t, func() { f.act(1) }, func() bool { return pet.Dead })
	if pet.HP != 0 || pet.Exp != 1000 { // 倒下不扣經驗
		t.Errorf("寵物死亡：HP=%d 經驗=%d", pet.HP, pet.Exp)
	}
	f.act(20)
	if p.HP != hp || mob.AggroTarget != 0 {
		t.Errorf("寵物死後不應去打主人：HP %d → %d 目標 %d", hp, p.HP, mob.AggroTarget)
	}
	// 已經死了就不會再受傷
	woundCompanion(f.deps, petCompanion(pet), mob.ID, 10)
	if pet.HP != 0 {
		t.Errorf("屍體 HP=%d", pet.HP)
	}
}

// 技能召喚的戰死就消失；馴服的怪物倒下 10 秒後消失，期間不能下指令。
func TestSummonDeath(t *testing.T) {
	f := newCompanionField(t)
	ws := f.deps.World
	f.drain()
	sum := f.addSummon(false)
	woundCompanion(f.deps, summonCompanion(sum), f.mob.ID, 9999)
	if ws.GetSummon(sum.ID) != nil || !hasSkillEffectPacket(drainSkillTestPackets(f.owner.Session), sum.ID, summonVanishGfx) {
		t.Error("技能召喚的召喚獸戰死應消失")
	}

	tamed := f.addSummon(true)
	addCompanionHate(f.mob, f.owner.CharID, tamed.ID, 5)
	tamed.HP = 1
	strikeUntil(t, func() {
		f.mob.AttackTimer = 0
		f.npcAI.tickMonsterAI(f.mob)
	}, func() bool { return tamed.Dead })
	packets := drainSkillTestPackets(f.owner.Session)
	if ws.GetSummon(tamed.ID) == nil || !hasActionGfxPacket(packets, tamed.ID, actionDie) || ws.OccupantAt(tamed.X, tamed.Y, tamed.MapID) == tamed.ID {
		t.Fatal("馴服的怪物應倒地並讓出格子")
	}
	if findCompanion(ws, tamed.ID) != nil {
		t.Error("屍體不能當目標")
	}
	f.companionTick(summonCorpseTicks - 1)
	if ws.GetSummon(tamed.ID) == nil {
		t.Fatal("屍體太早消失")
	}
	f.compAI.tickSummons()
	packets = drainSkillTestPackets(f.owner.Session)
	if ws.GetSummon(tamed.ID) != nil || !hasOpcodePacket(packets, packet.S_OPCODE_REMOVE_OBJECT) || hasSkillEffectPacket(packets, tamed.ID, summonVanishGfx) {
		t.Error("屍體時間到應安靜地消失")
	}
	removeSummon(ws, tamed) // 已經不在世界裡，什麼都不做
}

func TestCompanionsRegenerate(t *testing.T) {
	f := newCompanionField(t)
	tmpl := &data.NpcTemplate{HPR: 7, HPRInterval: 400, HP: 100}
	pet := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: f.owner.CharID, HP: 10, MaxHP: 100, X: f.owner.X, Y: f.owner.Y, MapID: f.owner.MapID}
	pet.UseTemplate(tmpl, nil)
	f.deps.World.AddPet(pet)
	sum := f.addSummon(true)
	sum.UseTemplate(tmpl, nil)
	sum.HP = 10
	f.companionTick(4)
	if pet.HP != 24 || sum.HP != 24 {
		t.Errorf("回血：寵物 %d 召喚獸 %d，應為 24", pet.HP, sum.HP)
	}
}

// findSkill 找出符合條件的第一個攻擊技能。
func (f *companionField) findSkill(t *testing.T, match func(*data.SkillInfo) bool) *data.SkillInfo {
	t.Helper()
	all := f.deps.Skills.All()
	slices.SortFunc(all, func(a, b *data.SkillInfo) int { return int(a.SkillID - b.SkillID) })
	for _, sk := range all {
		if match(sk) {
			return sk
		}
	}
	t.Fatal("技能表沒有符合的技能")
	return nil
}

// onlySkill 讓世界上只有 mobID 會技能，而且每次都觸發。
func (f *companionField) onlySkill(t *testing.T, mobID int32, fields string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mob_skill_list.yaml")
	table := fmt.Sprintf("mob_skills:\n  - mob_id: %d\n    skills:\n      - {act_no: 0, trigger_random: 100, trigger_range: -14, %s}\n", mobID, fields)
	if err := os.WriteFile(path, []byte(table), 0o600); err != nil {
		t.Fatal(err)
	}
	skills, err := data.LoadMobSkillTable(path)
	if err != nil || len(skills.Get(mobID)) != 1 {
		t.Fatalf("技能表：%v", err)
	}
	f.deps.MobSkills = skills
}

// 寵物與召喚獸會用自己的攻擊技能（Java: L1NpcInstance.onTarget）。
func TestCompanionUsesOwnSkills(t *testing.T) {
	f := newCompanionField(t)
	pet, mob := f.pet, f.mob
	pet.BaseLevel, pet.STR, pet.MP, pet.GfxID = 1, 18, 100, 999999
	mob.AC, mob.DamageReduction, mob.AttackTimer = 10, 0, 9999
	bystander := f.npc(t, 45005, mob.X, mob.Y+1)
	bystander.Impl = "L1Monster"
	// 出招 n 次，回傳主目標與旁邊怪物最大的一次傷害
	attack := func(n int) (best, beside int32) {
		for range n {
			for _, m := range []*world.NpcInfo{mob, bystander} {
				m.HP, m.MaxHP = 100000, 100000
			}
			pet.AggroTarget, pet.AttackTimer, pet.MoveTimer = mob.ID, 0, 9
			f.compAI.petAttackTarget(pet)
			best, beside = max(best, mob.MaxHP-mob.HP), max(beside, bystander.MaxHP-bystander.HP)
			f.drain()
		}
		return best, beside
	}

	// 普攻固定是 18/2+1+30/16 = 11，三倍物理技能是 33
	f.onlySkill(t, 1, "type: 1")
	if best, _ := attack(60); best != 11 {
		t.Errorf("普攻傷害 %d，應為 11", best)
	}
	f.onlySkill(t, highWolf, "type: 1, act_id: 30, gfx_id: 5, leverage: 30, range: 1")
	if best, beside := attack(60); best != 33 || beside != 0 {
		t.Errorf("三倍物理技能傷害 %d（旁邊 %d），應為 33", best, beside)
	}

	bolt := f.findSkill(t, func(sk *data.SkillInfo) bool {
		return dealsDamage(sk) && sk.Target == "attack" && sk.Area == 0 && sk.Ranged > 3 && sk.MpConsume > 0
	})
	blast := f.findSkill(t, func(sk *data.SkillInfo) bool { return dealsDamage(sk) && sk.Target == "attack" && sk.Area > 0 })
	f.onlySkill(t, highWolf, fmt.Sprintf("type: 2, skill_id: %d, leverage: 50", bolt.SkillID))
	pet.MP = int32(bolt.MpConsume) + 1
	if best, beside := attack(1); best == 0 || beside != 0 || pet.MP != 1 {
		t.Errorf("單體魔法傷害 %d（旁邊 %d）魔力剩 %d", best, beside, pet.MP)
	}
	// 技能表有指定消耗時照指定的扣
	f.onlySkill(t, highWolf, fmt.Sprintf("type: 2, skill_id: %d, mp_consume: 60", bolt.SkillID))
	pet.MP = 100
	if best, _ := attack(1); best == 0 || pet.MP != 40 {
		t.Errorf("指定消耗 60：傷害 %d，魔力剩 %d", best, pet.MP)
	}
	f.onlySkill(t, highWolf, fmt.Sprintf("type: 2, skill_id: %d, gfx_id: 7", blast.SkillID))
	if best, beside := attack(3); best == 0 || beside == 0 {
		t.Errorf("範圍魔法傷害 %d，旁邊 %d", best, beside)
	}

	// 還沒走到旁邊也能施法；技能打不到就靠過去
	f.deps.World.UpdatePetPosition(pet.ID, mob.X-3, mob.Y, 0)
	f.onlySkill(t, highWolf, fmt.Sprintf("type: 2, skill_id: %d", bolt.SkillID))
	if best, _ := attack(1); best == 0 || pet.X != mob.X-3 {
		t.Error("射程內應直接施法")
	}
	f.onlySkill(t, highWolf, "type: 1, range: 1")
	pet.MoveTimer = 0
	if f.compAI.petAttackTarget(pet); mob.HP != mob.MaxHP && pet.X == mob.X-3 {
		t.Error("物理技能打不到時應靠過去")
	}
	if best, _ := attack(5); best != 0 && chebyshev32(pet.X, pet.Y, mob.X, mob.Y) > 1 {
		t.Error("隔空打到了")
	}

	// 傷不了的怪物
	f.deps.World.UpdatePetPosition(pet.ID, mob.X-1, mob.Y, 0)
	mob.AddDebuff(50, 100)
	f.onlySkill(t, highWolf, "type: 1, leverage: 30, range: 1")
	if best, _ := attack(20); best != 0 {
		t.Errorf("冰矛圍籬中的怪物受到 %d", best)
	}
	mob.RemoveDebuff(50)

	// 召喚獸走同一套
	sum := f.addSummon(true)
	sum.Level, sum.STR, sum.AggroTarget = 1, 18, mob.ID
	f.onlySkill(t, sum.NpcID, "type: 1, leverage: 30, range: 1")
	strikeUntil(t, func() { f.compAI.summonAttackTarget(sum) }, func() bool { return mob.HP < mob.MaxHP })
	if got := mob.MaxHP - mob.HP; got != 30 {
		t.Errorf("召喚獸三倍技能傷害 %d，應為 30", got)
	}
}

func TestCompanionSkillFilter(t *testing.T) {
	f := newCompanionField(t)
	bolt := f.findSkill(t, dealsDamage)
	curse := f.findSkill(t, func(sk *data.SkillInfo) bool { return !dealsDamage(sk) })
	for _, tt := range []struct {
		name string
		sk   data.MobSkill
		want bool
	}{
		{"物理", data.MobSkill{Type: 1}, true},
		{"傷害魔法", data.MobSkill{Type: 2, SkillID: int(bolt.SkillID)}, true},
		{"沒有傷害的魔法", data.MobSkill{Type: 2, SkillID: int(curse.SkillID)}, false},
		{"不存在的魔法", data.MobSkill{Type: 2, SkillID: 999999}, false},
		{"召喚", data.MobSkill{Type: 3}, false},
		{"有次數限制", data.MobSkill{Type: 1, TriggerCount: 1}, false},
		{"有冷卻", data.MobSkill{Type: 1, ReuseDelay: 1000}, false},
		{"對自己", data.MobSkill{Type: 1, ChangeTarget: 2}, false},
		{"看同伴血量", data.MobSkill{Type: 1, TriggerCompanionHP: 50}, false},
	} {
		if got := companionCanUse(tt.sk, f.deps.Skills); got != tt.want {
			t.Errorf("%s：%v，應為 %v", tt.name, got, tt.want)
		}
	}
	// 表裡的寵物都有會用的攻擊技能
	if !slices.ContainsFunc(f.deps.MobSkills.Get(45034), func(sk data.MobSkill) bool { return companionCanUse(sk, f.deps.Skills) }) {
		t.Error("牧羊犬應有攻擊技能")
	}
}

func TestMonsterSkillsOnCompanion(t *testing.T) {
	f := newCompanionField(t)
	pet, mob, p, ai := f.pet, f.mob, f.owner, f.npcAI
	damaging := func(sk *data.SkillInfo) bool { return sk.DamageDice > 0 && sk.DamageValue > 0 }
	bolt := f.findSkill(t, func(sk *data.SkillInfo) bool {
		return damaging(sk) && sk.Target == "attack" && sk.Area == 0 && sk.Ranged > 1
	})
	blast := f.findSkill(t, func(sk *data.SkillInfo) bool { return damaging(sk) && sk.Target == "attack" && sk.Area > 0 })
	quake := f.findSkill(t, func(sk *data.SkillInfo) bool { return damaging(sk) && sk.Target == "none" && sk.Area > 0 })
	curse := f.findSkill(t, func(sk *data.SkillInfo) bool {
		return sk.Target == "attack" && sk.DamageDice == 0 && sk.DamageValue == 0
	})
	sum := f.addSummon(true)
	use := func(cmd scripting.AICommand) (used bool, petLoss, sumLoss, ownerLoss int32) {
		pet.HP, sum.HP, p.HP, p.MaxHP, mob.MP = pet.MaxHP, sum.MaxHP, 30000, 30000, 500
		used = ai.useSkillOnCompanion(mob, petCompanion(pet), cmd)
		f.drain()
		return used, pet.MaxHP - pet.HP, sum.MaxHP - sum.HP, p.MaxHP - p.HP
	}

	magic := func(id int32) scripting.AICommand {
		return scripting.AICommand{Type: "skill", SkillType: 2, SkillID: int(id)}
	}
	if used, petLoss, sumLoss, ownerLoss := use(magic(bolt.SkillID)); !used || petLoss == 0 || sumLoss != 0 || ownerLoss != 0 {
		t.Errorf("單體魔法 %d：%v 寵物 -%d 召喚獸 -%d 主人 -%d", bolt.SkillID, used, petLoss, sumLoss, ownerLoss)
	}
	if mob.MP != 500-int32(bolt.MpConsume) {
		t.Errorf("魔力剩 %d", mob.MP)
	}
	for _, sk := range []*data.SkillInfo{blast, quake} {
		cmd := magic(sk.SkillID)
		cmd.GfxID, cmd.Leverage = 77, 20
		if used, petLoss, sumLoss, ownerLoss := use(cmd); !used || petLoss == 0 || sumLoss == 0 || ownerLoss == 0 {
			t.Errorf("範圍魔法 %d 應打到所有人：%v 寵物 -%d 召喚獸 -%d 主人 -%d", sk.SkillID, used, petLoss, sumLoss, ownerLoss)
		}
	}
	for name, id := range map[string]int32{"沒有傷害的": curse.SkillID, "不存在的": 999999} {
		if used, petLoss, _, _ := use(magic(id)); used || petLoss != 0 {
			t.Errorf("%s技能對寵物用不成", name)
		}
	}
	mob.AddDebuff(64, 10)
	if used, _, _, _ := use(magic(bolt.SkillID)); used || mob.HasDebuff(64) {
		t.Error("沉默中施法應失敗並解除沉默")
	}

	// 物理技能：單體只打寵物，方框打到面前所有人
	pet.X, sum.X, sum.Y = mob.X-1, mob.X-2, mob.Y
	hitAll := func(cmd scripting.AICommand) (petHit, sumHit, ownerHit bool) {
		for range 100 {
			_, a, b, c := use(cmd)
			petHit, sumHit, ownerHit = petHit || a > 0, sumHit || b > 0, ownerHit || c > 0
		}
		return petHit, sumHit, ownerHit
	}
	single := scripting.AICommand{Type: "skill", SkillType: 1, ActID: 1, GfxID: 5, Leverage: 20, Range: 2}
	if a, b, c := hitAll(single); !a || b || c {
		t.Errorf("單體物理技能：寵物 %v 召喚獸 %v 主人 %v", a, b, c)
	}
	box := single
	box.AreaWidth, box.AreaHeight = 2, 5
	if a, b, c := hitAll(box); !a || !b || !c {
		t.Errorf("範圍物理技能：寵物 %v 召喚獸 %v 主人 %v", a, b, c)
	}
	// 目標是玩家時，方框裡的寵物一樣會被打到
	pet.HP = pet.MaxHP
	for range 50 {
		p.HP = p.MaxHP
		ai.executeNpcPhysicalSkill(mob, p, 1, 0, 20, 5, 2, 5)
		f.drain()
	}
	if pet.HP == pet.MaxHP {
		t.Error("打玩家的範圍技能也應打到寵物")
	}

	// 太遠
	pet.X = mob.X - 25
	if used, _, _, _ := use(single); used {
		t.Error("物理技能超出距離")
	}
	if used, _, _, _ := use(magic(bolt.SkillID)); used {
		t.Error("魔法超出距離")
	}
	ai.npcAttackCompanion(mob, petCompanion(pet))
	if pet.HP != pet.MaxHP {
		t.Error("普攻超出距離")
	}
}

// 怪物 AI 每個動作對寵物的執行結果。
func TestMonsterCommandsOnCompanion(t *testing.T) {
	f := newCompanionField(t)
	pet, mob, p, ai := f.pet, f.mob, f.owner, f.npcAI
	hated := func() bool { return mob.CompanionHate[pet.ID].Hate > 0 }
	place := func(dist int32) {
		f.deps.World.UpdatePetPosition(pet.ID, mob.X-dist, mob.Y, 0)
		ClearHateList(mob)
		addCompanionHate(mob, p.CharID, pet.ID, 50)
	}
	distance := func() int32 { return chebyshev32(mob.X, mob.Y, pet.X, pet.Y) }

	// 追上去打
	place(5)
	strikeUntil(t, func() { f.act(1) }, func() bool { return pet.HP < pet.MaxHP })

	// 遠程怪物用遠程攻擊
	place(4)
	mob.Ranged, pet.HP = 8, pet.MaxHP
	x := mob.X
	strikeUntil(t, func() { f.act(1) }, func() bool { return pet.HP < pet.MaxHP })
	if mob.X != x {
		t.Error("遠程怪物不需要靠近")
	}
	mob.Ranged = 1

	// 黑闇之影追不到，太遠就放棄
	place(5)
	mob.AddDebuff(skillDarkness, 10)
	if f.act(1); hated() {
		t.Error("黑闇之影應追不到寵物")
	}
	mob.RemoveDebuff(skillDarkness)
	place(20)
	if f.act(1); hated() {
		t.Error("距離太遠應放棄")
	}

	// 膽小的動物會逃
	place(2)
	speed := mob.AtkSpeed
	mob.AtkSpeed = 0
	if before := distance(); func() bool { f.act(1); return distance() <= before }() {
		t.Error("沒有攻擊力的動物應逃走")
	}
	mob.AtkSpeed = speed

	if ai.actOnCompanion(mob, petCompanion(pet), scripting.AICommand{Type: "summon"}) {
		t.Error("與目標無關的動作應走一般流程")
	}
}

// 對寵物用不成的技能改成普攻，用得成的照技能冷卻。
func TestMonsterSkillFallsBackToAttackOnCompanion(t *testing.T) {
	f := newCompanionField(t)
	pet, mob := f.pet, f.mob
	curse := f.findSkill(t, func(sk *data.SkillInfo) bool { return sk.Target == "attack" && !dealsDamage(sk) })
	f.onlySkill(t, 45005, fmt.Sprintf("type: 2, skill_id: %d", curse.SkillID))
	mob.MP, mob.MaxMP = 9999, 9999
	addCompanionHate(mob, f.owner.CharID, pet.ID, 50)
	f.act(50)
	if pet.HP == pet.MaxHP {
		t.Error("技能對寵物無效時應改用普攻")
	}
}

// 技能後的等待看怪物目前外型做那個動作的長度（Java: L1MobSkillUse 的 _sleepTime）。
func TestMobSkillCooldownFollowsAnimation(t *testing.T) {
	w := newFullWorld(t)
	ai := w.npcAI
	mob := w.npc(t, 45008, sweepX, sweepY)
	spr := w.deps.SprTable
	actID := 0
	for id := range 40 {
		if ms := spr.GetSprSpeed(int(mob.GfxID), id); id != 18 && id != 19 && ms > 800 {
			actID = id
		}
	}
	if actID == 0 {
		t.Fatal("外型沒有長動作")
	}
	animation := spr.GetSprSpeed(int(mob.GfxID), actID) / world.TickMillis
	var spell *data.SkillInfo
	for _, sk := range w.deps.Skills.All() {
		if ms := spr.GetSprSpeed(int(mob.GfxID), sk.ActionID); sk.ActionID > 0 && ms > 800 {
			spell = sk
			break
		}
	}
	if spell == nil {
		t.Fatal("沒有可用的技能動作")
	}
	mob.AtkSpeed, mob.AtkMagicSpeed, mob.SubMagicSpeed = 4000, 5000, 6000
	mob.Behavior.Brave = false
	const attack, magic, sub = 4000 / world.TickMillis, 5000 / world.TickMillis, 6000 / world.TickMillis
	for _, tt := range []struct {
		name string
		cmd  scripting.AICommand
		want int
	}{
		{"物理技能照動作", scripting.AICommand{Type: "skill", SkillType: 1, ActID: actID}, animation},
		{"物理技能沒有動作", scripting.AICommand{Type: "skill", SkillType: 1}, attack},
		{"魔法照動作", scripting.AICommand{Type: "skill", SkillType: 2, ActID: actID, SkillID: 1}, animation},
		{"魔法沒有動作時用技能的", scripting.AICommand{Type: "skill", SkillType: 2, SkillID: int(spell.SkillID)}, spr.GetSprSpeed(int(mob.GfxID), spell.ActionID) / world.TickMillis},
		{"魔法查不到技能", scripting.AICommand{Type: "skill", SkillType: 2, SkillID: 999999}, sub},
		{"召喚照動作", scripting.AICommand{Type: "summon", SkillType: 3, ActID: actID}, animation},
		{"召喚沒有動作", scripting.AICommand{Type: "summon", SkillType: 3}, sub},
		{"變形照動作", scripting.AICommand{Type: "poly", SkillType: 4, ActID: actID}, animation},
		{"l1j-tw 沒有的範圍技能", scripting.AICommand{Type: "area_silence", SkillType: 11, ActID: actID}, sub},
	} {
		mob.AttackTimer = 0
		if ai.recordMobSkillSuccess(mob, tt.cmd, false); mob.AttackTimer != 0 {
			t.Errorf("%s：沒用成不應冷卻", tt.name)
		}
		if ai.recordMobSkillSuccess(mob, tt.cmd, true); mob.AttackTimer != max(minNpcAttackTicks, tt.want) {
			t.Errorf("%s：等 %d，應為 %d", tt.name, mob.AttackTimer, tt.want)
		}
	}

	// 變身後看新外型；查不到動作就用模板的施法速度
	mob.GfxID = 999999
	mob.AttackTimer = 0
	bolt := 0
	for _, sk := range w.deps.Skills.All() {
		if sk.Target == "attack" && int(sk.SkillID) != mobSkillTurnUndeadID {
			bolt = int(sk.SkillID)
			break
		}
	}
	if ai.recordMobSkillSuccess(mob, scripting.AICommand{Type: "skill", SkillType: 2, SkillID: bolt, ActID: 30}, true); mob.AttackTimer != magic {
		t.Errorf("未知外型：等 %d，應為 %d", mob.AttackTimer, magic)
	}
}

// 分掉落物時，寵物與召喚獸的仇恨算主人的，召喚獸已經消失也算。
func TestDropHateIncludesCompanions(t *testing.T) {
	w := newFullWorld(t)
	a, b := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	npc := &world.NpcInfo{}
	AddHate(npc, a.SessionID, 30)
	if got := hateWithCompanions(npc, w.deps.World); got[a.SessionID] != 30 || len(got) != 1 {
		t.Errorf("沒有寵物 %v", got)
	}
	addCompanionHate(npc, a.CharID, 1, 20)
	addCompanionHate(npc, b.CharID, 2, 40)
	addCompanionHate(npc, 999, 3, 70) // 主人不在線上
	addCompanionHate(npc, b.CharID, 2, 0)
	got := hateWithCompanions(npc, w.deps.World)
	if got[a.SessionID] != 50 || got[b.SessionID] != 40 || len(got) != 2 || npc.HateList[a.SessionID] != 30 {
		t.Errorf("合計 %v，原本 %v", got, npc.HateList)
	}
}

// 正在跟寵物打的怪物不會被同伴的仇恨拉走。
func TestBusyMonsterIgnoresFamilyLink(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	busy := &world.NpcInfo{ID: 5}
	addCompanionHate(busy, p.CharID, 7, 3)
	leader := &world.NpcInfo{ID: 6}
	leader.GroupInfo = &world.MobGroupInfo{Members: []*world.NpcInfo{leader, busy}}
	AddHate(leader, p.SessionID, 10)
	if len(busy.HateList) != 0 || busy.AggroTarget != 0 {
		t.Errorf("仇恨 %v 目標 %d", busy.HateList, busy.AggroTarget)
	}
}

// 寵物盔甲讓防禦變好（AC 變低），進化時先脫下再換成新種類的數值。
func TestPetArmorImprovesAC(t *testing.T) {
	f := newPetFlow(t)
	var npcID int32
	for id := int32(45000); id < 47000 && npcID == 0; id++ {
		if pt := f.deps.PetTypes.Get(id); pt != nil && pt.CanEquip && !petNoEquipNpcIDs[id] && f.deps.Npcs.Get(id) != nil {
			npcID = id
		}
	}
	pet, _ := f.adopt(t, npcID)
	base := pet.AC
	if tmpl := f.deps.Npcs.Get(npcID); base != tmpl.AC || pet.BaseLevel != tmpl.Level || pet.MoveSpd <= 0 {
		t.Fatalf("寵物數值 AC=%d 模板等級=%d 移動=%d", base, pet.BaseLevel, pet.MoveSpd)
	}
	f.give(t, pet, 40766) // 寵物鏈甲 -20
	f.pets.UsePetItem(f.owner.Session, pet, len(pet.Items)-1)
	if pet.AC != base-20 {
		t.Fatalf("穿上鏈甲 AC %d → %d", base, pet.AC)
	}
	f.pets.UsePetItem(f.owner.Session, pet, len(pet.Items)-1)
	if pet.AC != base {
		t.Errorf("脫下後 AC=%d，應為 %d", pet.AC, base)
	}
}
