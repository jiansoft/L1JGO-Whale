package system

// 戰鬥規則函式的邊界：機率上下限、視線、耐久、吸取與弱點加成。

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

func TestShockStunAndWeaknessBounds(t *testing.T) {
	w := newFullWorld(t)
	caster, target := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	npc := w.npc(t, 45005, caster.X+1, caster.Y)
	for _, c := range []struct {
		level, targetLevel, intel, hit, resist int16
	}{{1, 99, 3, -500, 0}, {50, 50, 30, 0, 0}, {99, 1, 50, 500, 0}, {99, 1, 127, 0, 500}} {
		caster.Level, target.Level, npc.Level = c.level, c.targetLevel, c.targetLevel
		caster.Intel, caster.OriginalMagicHit, target.RegistStun = c.intel, c.hit, c.resist
		for _, p := range []int{shockStunPlayerProbability(caster, target), shockStunNpcProbability(caster, npc)} {
			if p < 0 || p > 100 {
				t.Fatalf("%+v：機率 %d", c, p)
			}
		}
		w.skill.calcArmorBreakProb(caster, target)
		w.skill.calcArmorBreakProbNpc(caster, npc)
		w.skill.checkShockStunNpcSuccess(caster, npc)
	}
	if shockStunPlayerProbability(nil, target)+shockStunNpcProbability(caster, nil)+shockStunNpcCasterProbability(nil, target, 0) != 0 {
		t.Fatal("缺少對象機率應為 0")
	}
	if p := shockStunNpcCasterProbability(npc, target, -1); p < 0 || p > 100 {
		t.Fatalf("NPC 施放機率 %d", p)
	}

	caster.WeaknessTargetID, caster.FoeSlayerBonusDmg = 7, 5
	for level, want := range []int32{0, 25, 45, 65, 0} {
		caster.WeaknessLevel = int16(level)
		if got := dragonKnightWeaknessFoeSlayerBonus(caster, 7); got != want {
			t.Fatalf("弱點 %d：%d", level, got)
		}
	}
	if dragonKnightWeaknessFoeSlayerBonus(caster, 8) != 0 {
		t.Fatal("換目標不加成")
	}
	for chance, want := range map[int]bool{-1: false, 1000: true} {
		skill := &data.SkillInfo{ProbabilityValue: max(chance, 0)}
		if chance > 0 && foeSlayerStunSuccess(skill) != want {
			t.Fatal("超過 100% 應必定成功")
		}
	}

	sword := give(t, w.deps, caster, 35, 1)
	caster.Equip.Set(world.SlotWeapon, sword)
	info := w.deps.Items.Get(35)
	if w.skill.foeSlayerWeaponDamage(caster, "large") != info.DmgLarge || w.skill.foeSlayerWeaponDamage(caster, "small") != info.DmgSmall {
		t.Fatal("屠宰者應依目標體型取武器傷害")
	}
	for _, size := range []string{"", "large"} {
		npc.Size = size
		for range 30 {
			if w.skill.calcFoeSlayerNpcHitDamage(caster, npc) < 0 {
				t.Fatal("傷害不可為負")
			}
			npc.AddDebuff(112, 10)
		}
	}
}

func TestWeaponDurabilityAndDrainLimits(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	sword := give(t, w.deps, p, 35, 1)
	for _, scripted := range []bool{true, false} {
		if !scripted {
			w.deps.Scripting = nil
		}
		for _, bless := range []byte{0, 1} {
			sword.Bless, sword.EnchantLvl, sword.Durability = bless, -9, 0
			for range 3000 {
				result := calcEquippedWeaponDurabilityDamage(sword, w.deps)
				if result.ShouldDamage {
					sword.Durability++
				}
				if int(sword.Durability) > max(result.MaxDurability, 0) {
					t.Fatalf("耐久超過上限 %d/%d", sword.Durability, result.MaxDurability)
				}
			}
		}
	}
	p.Equip.Set(world.SlotWeapon, sword)
	damageEquippedWeaponDurability(nil, w.deps, false)
	p.ActiveBuffs = map[int32]*world.ActiveBuff{175: activeBuff(175, 100)}
	sword.Durability = 0
	damageEquippedWeaponDurability(p, w.deps, false)
	if sword.Durability != 0 {
		t.Fatal("祝福魔法武器不損壞")
	}

	npc := w.npc(t, 45005, p.X+1, p.Y)
	npc.HP, npc.MP = 3, 2
	p.HP, p.MaxHP, p.MP, p.MaxMP = 99, 100, 99, 100
	p.DrainDiceHP, p.DrainSuckingHP, p.DrainDiceMP, p.DrainSuckingMP = 100, 50, 100, 50
	applyWeaponDrain(p, npc)
	if npc.HP != 0 || npc.MP != 0 || p.HP != 100 || p.MP != 100 {
		t.Fatalf("吸取不可超過雙方上限：npc %d/%d 玩家 %d/%d", npc.HP, npc.MP, p.HP, p.MP)
	}
}

func TestNpcSkillHelperBounds(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	npc := w.npc(t, 45005, p.X+2, p.Y)
	if mobSkillTriggerDistanceLikeJava(0, 1) || !mobSkillTriggerDistanceLikeJava(-3, 3) || mobSkillTriggerDistanceLikeJava(-3, 4) ||
		!mobSkillTriggerDistanceLikeJava(3, 3) || mobSkillTriggerDistanceLikeJava(3, 2) {
		t.Fatal("觸發距離")
	}
	if npcMobSkillReuseDelayTicksLikeJava(0) != 0 || npcMobSkillReuseDelayTicksLikeJava(1) != 1 || npcMobSkillReuseDelayTicksLikeJava(401) != 3 {
		t.Fatal("冷卻換算")
	}
	if applyNpcMagicLeverageLikeJava(100, 0) != 100 || applyNpcMagicLeverageLikeJava(1, 1) != 1 || applyNpcMagicLeverageLikeJava(100, 20) != 200 {
		t.Fatal("威力倍率")
	}
	npc.Intel, npc.Lawful = 60, 1000
	skill := &data.SkillInfo{DamageDice: 8, DamageValue: 3}
	for _, leverage := range []int{-1, 10, 30} {
		if calcNpcHealingLikeJava(npc, skill, leverage) <= 0 {
			t.Fatal("治癒量應為正")
		}
	}
	if calcNpcHealingLikeJava(npc, &data.SkillInfo{}, 10) != 0 || calcNpcHealingLikeJava(nil, skill, 10) != 0 {
		t.Fatal("無骰數不治癒")
	}
	if !npcSkillTargetInRangeLikeJava(npc, p, -1) || npcSkillTargetInRangeLikeJava(npc, p, 1) || npcSkillTargetInRangeLikeJava(nil, p, 1) {
		t.Fatal("技能射程")
	}
	for heading := int16(-1); heading <= 8; heading++ {
		npcPhysicalSkillBoxContainsLikeJava(npc, p, heading, 3, 6)
	}
	if npcPhysicalSkillBoxContainsLikeJava(npc, p, 0, 3, 0) {
		t.Fatal("高度 0 不含任何目標")
	}
	p.X, p.Y = npc.X, npc.Y
	if !npcPhysicalSkillBoxContainsLikeJava(npc, p, 0, 3, 3) || !w.npcAI.npcHasMoveDirectionToTargetLikeJava(npc, p) {
		t.Fatal("同格必定命中")
	}
	npc.NpcID, npc.HiddenStatus = 81163, world.NpcHiddenKirtas
	npc.AddDebuff(mobSkillKirtasBarrier1, 10)
	tickNpcKirtasBarrierLikeJava(npc)
	tickNpcKirtasBarrierLikeJava(nil)
	if npc.KirtasBarrierTicks != 1 {
		t.Fatal("結界計時")
	}

	far := func(apply func()) {
		p.Dead, p.Invisible, p.AccessLevel, p.HP, p.MapID, p.ShowID = false, false, 0, p.MaxHP, npc.MapID, npc.ShowID
		p.X, p.Y = npc.X+2, npc.Y
		apply()
		if w.npcAI.npcCanAcquireTargetLikeJava(npc, p) {
			t.Fatalf("不可鎖定：%+v", p.Name)
		}
	}
	far(func() { p.Dead = true })
	far(func() { p.Invisible = true })
	far(func() { p.AccessLevel = 200 })
	far(func() { p.ShowID++ })
	p.Dead, p.Invisible, p.AccessLevel, p.ShowID, p.X = false, true, 0, npc.ShowID, npc.X+50
	if w.npcAI.npcCanKeepTargetLikeJava(npc, p) {
		t.Fatal("超出距離應放棄")
	}
	p.X = npc.X + 2
	if w.npcAI.npcCanKeepTargetLikeJava(npc, p) {
		t.Fatal("隱身且不在仇恨清單應放棄")
	}
}

func TestDragonKnightWeaknessProgression(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	defer func(orig func(int) int) { dragonKnightWeaknessRoll = orig }(dragonKnightWeaknessRoll)
	roll := 0
	dragonKnightWeaknessRoll = func(int) int { return roll }
	p.ClassType = dragonKnightClassType

	applyDragonKnightWeaknessExposure(nil, 1, 0, chainSwordType)
	applyDragonKnightWeaknessExposure(p, 1, 0, "sword")
	if p.WeaknessLevel != 0 {
		t.Fatal("只有鎖鏈劍才會暴露弱點")
	}
	// 每個等級在「必中」「進階」「落空」三種擲骰下的結果
	for _, c := range []struct {
		start int16
		roll  int
		want  int16
	}{
		{0, 0, 1}, {0, 99, 0}, {1, 0, 1}, {1, 20, 2}, {1, 99, 1},
		{2, 0, 2}, {2, 20, 3}, {2, 99, 2}, {3, 0, 3}, {3, 20, 3}, {3, 99, 3},
	} {
		p.WeaknessLevel, p.WeaknessTargetID, roll = c.start, 7, c.roll
		applyDragonKnightWeaknessExposure(p, 7, 0, chainSwordType)
		if p.WeaknessLevel != c.want {
			t.Errorf("等級 %d 擲 %d → %d，應為 %d", c.start, c.roll, p.WeaknessLevel, c.want)
		}
	}
	// 換目標重新計算；特殊武器機率較高
	p.WeaknessLevel, p.WeaknessTargetID, roll = 3, 7, 20
	applyDragonKnightWeaknessExposure(p, 8, dragonKnightWeaknessOtherItemID, chainSwordType)
	if p.WeaknessTargetID != 8 || p.WeaknessLevel != 1 {
		t.Fatalf("換目標後應從 1 開始：目標 %d 等級 %d", p.WeaknessTargetID, p.WeaknessLevel)
	}
	clearDragonKnightWeakness(nil)
	if foeSlayerStunSeconds(nil) != foeSlayerDefaultStunSec || foeSlayerStunSeconds(&data.SkillInfo{BuffDuration: 9}) != 9 {
		t.Fatal("暈眩秒數")
	}
}

func TestLevelFromExpAndEquipRestrictions(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for _, exp := range []int32{0, 1, 1 << 30, 2_100_000_000} {
		p.Exp, p.Level = exp, 50
		syncLevelWithExp(p, w.deps)
		if p.Level < 1 || p.Level > playerMaxLevel {
			t.Fatalf("經驗 %d → 等級 %d", exp, p.Level)
		}
	}
	info := &data.ItemInfo{MinLevel: 10, MaxLevel: 20}
	for level, want := range map[int16]bool{9: false, 10: true, 20: true, 21: false} {
		if got := checkLevelRestriction(p.Session, level, info); got != want {
			t.Errorf("等級 %d：%v", level, got)
		}
	}
	if !checkLevelRestriction(p.Session, 99, &data.ItemInfo{}) {
		t.Fatal("沒有限制")
	}
	eq := &EquipSystem{}
	if eq.countEquippedHasteItems(p) != 0 {
		t.Fatal("沒有資料時為 0")
	}
	if w.skill.hasTwoHandSwordEquipped(nil) {
		t.Fatal("沒有玩家")
	}
	for class := int16(0); class <= 7; class++ {
		for _, info := range []*data.ItemInfo{{}, {UseRoyal: true, UseKnight: true, UseElf: true, UseMage: true, UseDarkElf: true, UseDragonKnight: true, UseIllusionist: true}} {
			canClassUse(class, info)
		}
	}
}

func TestNpcTimingHelpers(t *testing.T) {
	npc := &world.NpcInfo{MoveSpeed: 640}
	base := calcNpcMoveTicks(npc)
	npc.AddDebuff(29, 10)
	if calcNpcMoveTicks(npc) != base*2 {
		t.Fatal("緩速術應讓移動間隔加倍")
	}
	if calcNpcMoveTicks(&world.NpcInfo{MoveSpeed: 100}) != 2 || calcNpcMoveTicks(&world.NpcInfo{}) != 4 {
		t.Fatal("移動間隔下限與預設值")
	}

	tickNpcMobSkillDelaysLikeJava(nil)
	npc.MobSkillDelayTicks = map[int]int{1: 1, 2: 3}
	npc.MobSkillTypeDelayTicks = map[int]int{5: 1, 6: 4}
	tickNpcMobSkillDelaysLikeJava(npc)
	if _, ok := npc.MobSkillDelayTicks[1]; ok || npc.MobSkillDelayTicks[2] != 2 {
		t.Fatalf("技能冷卻 %v", npc.MobSkillDelayTicks)
	}
	if _, ok := npc.MobSkillTypeDelayTicks[5]; ok || npc.MobSkillTypeDelayTicks[6] != 3 {
		t.Fatalf("類型冷卻 %v", npc.MobSkillTypeDelayTicks)
	}
	recordNpcMobSkillUseLikeJava(nil, 1)
	recordNpcMobSkillUseLikeJava(npc, 7)
	recordNpcMobSkillUseLikeJava(npc, 7)
	if npc.MobSkillUseCounts[7] != 2 {
		t.Fatal("使用次數")
	}
	for in, want := range map[int]int{0: 0, -5: 0, 1: 1, 200: 1, 201: 2, 1000: 5} {
		if got := npcMobSkillReuseDelayTicksLikeJava(in); got != want {
			t.Errorf("冷卻 %dms → %d tick，應為 %d", in, got, want)
		}
	}
	if (&NpcAISystem{}).calcNpcWeaponBreakDurabilityDamageLikeJava(nil) != 1 {
		t.Fatal("沒有資料時固定破壞 1 點")
	}
}

func TestDarkElfDamageHelpers(t *testing.T) {
	if doubleBreakChance(nil, "sword") != 0 || doubleBreakLevelBonus(nil) != 0 {
		t.Fatal("非爪類沒有雙重破壞機率")
	}
	p := &world.PlayerInfo{Level: 40}
	if doubleBreakLevelBonus(p) != 0 {
		t.Fatal("45 級以下沒有等級加成")
	}
	p.Level = 70
	claw, edoryu := doubleBreakChance(p, "claw"), doubleBreakChance(p, "edoryu")
	if claw <= doubleBreakBaseChance || edoryu != claw+doubleBreakEdoryuBonus {
		t.Fatalf("爪 %d 雙刀 %d", claw, edoryu)
	}
	if got, used := burningSlashDamage(nil, nil, 5, "claw"); got != 5 || used {
		t.Fatal("沒有攻擊者")
	}
	p.AddBuff(&world.ActiveBuff{SkillID: 182, TicksLeft: 100})
	if got, used := burningSlashDamage(nil, p, 10, "bow"); got != 10 || used {
		t.Fatal("弓不吃燃燒斬")
	}
	if got, used := burningSlashDamage(nil, p, 10, "sword"); got != 20 || !used {
		t.Fatalf("燃燒斬 +10：%d %v", got, used)
	}
	if got := darkElfPhysicalDamageWithRolls(nil, 9, "claw", 0, 0); got != 9 {
		t.Fatal("沒有攻擊者")
	}
}
