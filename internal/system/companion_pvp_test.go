package system

import (
	"fmt"
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
)

const (
	testTwoHandSword int32 = 16
	testBow          int32 = 167
	testArrow        int32 = 40743
)

// petFight 是野外的主人（甲）與寵物，以及站在寵物旁邊、帶著自己寵物的對手（乙）。
type petFight struct {
	*companionField
	rival    *world.PlayerInfo
	rivalPet *world.PetInfo
}

func newPetFight(t *testing.T) *petFight {
	t.Helper()
	f := newCompanionField(t)
	pet := f.pet
	rival := f.player(t, 2, "乙")
	rival.HP, rival.MaxHP, rival.DmgMod, rival.BowDmgMod, rival.HitMod, rival.BowHitMod = 30000, 30000, 200, 200, 200, 200
	f.deps.World.UpdatePosition(rival.SessionID, pet.X, pet.Y+1, pet.MapID, 0)
	other := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: rival.CharID, NpcID: highWolf, Level: 30, AC: 10, STR: 12,
		HP: 5000, MaxHP: 5000, Ranged: 1, AtkSpeed: 200, Status: world.PetStatusAggressive, X: pet.X - 1, Y: pet.Y + 1, MapID: pet.MapID}
	f.deps.World.AddPet(other)
	f.drain()
	return &petFight{companionField: f, rival: rival, rivalPet: other}
}

// toTown 把所有人搬進安全區。
func (f *petFight) toTown(t *testing.T) {
	t.Helper()
	ws := f.deps.World
	if !f.deps.MapData.IsSafetyZone(sweepMap, sweepX, sweepY) || !f.deps.MapData.IsSafetyZone(sweepMap, sweepX+1, sweepY) {
		t.Fatal("測試地點應是安全區")
	}
	ws.UpdatePosition(f.rival.SessionID, sweepX, sweepY, sweepMap, 0)
	ws.UpdatePetPosition(f.pet.ID, sweepX+1, sweepY, 0)
}

func (f *petFight) cast(skillID int32, target int32) [][]byte {
	f.drain()
	skill := f.deps.Skills.Get(skillID)
	if skill.Target == "attack" {
		f.skill.executeAttackSkill(f.rival.Session, f.rival, skill, target)
	} else {
		f.skill.executeBuffSkill(f.rival.Session, f.rival, skill, target)
	}
	return drainSkillTestPackets(f.rival.Session)
}

// 玩家打寵物用打怪物的公式，最後只剩八分之一。
func TestPlayerDamageToCompanionIsOneEighth(t *testing.T) {
	f := newPetFight(t)
	give(t, f.deps, f.rival, testArrow, 5000)
	body := petBody(f.pet)
	best := func(ranged bool, hit func()) (most int32) {
		for range 300 {
			f.pet.HP = f.pet.MaxHP
			hit()
			most = max(most, f.pet.MaxHP-f.pet.HP)
			f.drain()
		}
		return most
	}
	for _, ranged := range []bool{false, true} {
		wield(t, f.deps, f.rival, map[bool]int32{false: 35, true: testBow}[ranged])
		var raw int
		for range 300 {
			if ranged {
				raw = max(raw, shotAtNpc(f.deps, f.rival, body, f.rival.Inv.FindByItemID(testArrow)).Attack().Damage)
			} else {
				s, _ := meleeOnNpc(f.rival, body, f.deps.Items)
				raw = max(raw, s.Attack().Damage)
			}
		}
		got := best(ranged, func() {
			if ranged {
				f.combat.processRangedAttackForPlayer(f.rival, f.pet.ID)
			} else {
				f.combat.processMeleeAttack(f.rival.SessionID, f.pet.ID)
			}
		})
		if want := int32(raw / 8); got < want-2 || got > want+2 || got == 0 {
			t.Errorf("遠程=%v：最大傷害 %d，應約 %d", ranged, got, want)
		}
	}
	if left := f.rival.Inv.FindByItemID(testArrow).Count; left != 4700 {
		t.Errorf("射 300 次剩 %d 支箭，應為 4700", left)
	}
}

func TestPlayerAttacksCompanion(t *testing.T) {
	f := newPetFight(t)
	pet, rival, ws := f.pet, f.rival, f.deps.World
	swing := func(n int) (lost int32) {
		for range n {
			before := pet.HP
			f.combat.processMeleeAttack(rival.SessionID, pet.ID)
			lost += before - pet.HP
			f.drain()
		}
		return lost
	}
	rival.AttackView = true
	wield(t, f.deps, rival, 35)
	f.rivalPet.Status = world.PetStatusAggressive
	mine := &world.SummonInfo{ID: world.NextNpcID(), OwnerCharID: rival.CharID, NpcID: 45005, HP: 10, MaxHP: 10,
		Status: world.SummonAlert, X: rival.X, Y: rival.Y + 1, MapID: rival.MapID}
	ws.AddSummon(mine)
	if swing(20) == 0 {
		t.Fatal("打不到別人的寵物")
	}
	if pet.AggroTarget != rival.CharID {
		t.Errorf("防禦中的寵物應還手，目標 %d", pet.AggroTarget)
	}
	if f.rivalPet.AggroTarget != pet.ID || mine.AggroTarget != pet.ID {
		t.Errorf("攻擊者自己的寵物與召喚獸應跟著打：%d %d", f.rivalPet.AggroTarget, mine.AggroTarget)
	}
	if rival.PinkName || rival.PKCount != 0 {
		t.Error("打寵物不算 PK")
	}

	f.rivalPet.Status, f.rivalPet.AggroTarget, mine.Status, mine.AggroTarget = world.PetStatusDefensive, 0, world.SummonDefensive, 0
	if swing(20) == 0 || f.rivalPet.AggroTarget != 0 || mine.AggroTarget != 0 {
		t.Error("防禦態勢的寵物不應主動幫忙")
	}

	for _, id := range []int32{npcIceLanceSkillID, npcEarthBindSkillID, npcFreezingBlizzardID} {
		pet.Statuses[id] = 100
		if lost := swing(20); lost != 0 {
			t.Errorf("凍結 %d 中受到 %d", id, lost)
		}
		delete(pet.Statuses, id)
	}
	pet.Statuses[skillFogOfSleep] = 100
	if swing(20) == 0 || pet.Statuses[skillFogOfSleep] != 0 {
		t.Error("受傷應該醒來")
	}

	// 燃燒擊砍加一次傷害，並顯示特效
	wield(t, f.deps, rival, testTwoHandSword)
	rival.AddBuff(&world.ActiveBuff{SkillID: 182, TicksLeft: 1000})
	strikeUntil(t, func() { swing(1) }, func() bool { return !rival.HasBuff(182) })

	// 打不到的、自己的都沒有反應
	rival.Inv, rival.Equip = world.NewInventory(), world.Equipment{}
	before := pet.HP
	if f.combat.processRangedAttackForPlayer(rival, pet.ID); pet.HP != before {
		t.Error("沒有箭不能射")
	}
	wield(t, f.deps, rival, 35)
	ownBefore := f.rivalPet.HP
	for range 20 {
		f.combat.processMeleeAttack(rival.SessionID, f.rivalPet.ID)
	}
	if f.rivalPet.HP != ownBefore {
		t.Error("不應打到自己的寵物")
	}
	ws.UpdatePetPosition(pet.ID, rival.X+3, rival.Y, 0)
	if swing(20) != 0 {
		t.Error("隔三格打到了")
	}
	ws.UpdatePetPosition(pet.ID, rival.X+1, rival.Y, 0)
	pet.ShowID = 9
	if swing(20) != 0 {
		t.Error("打到別的副本")
	}
	pet.ShowID = 0

	pet.HP, pet.Exp = 1, 1000
	pet.Statuses[skillSilence], pet.WeaponBroken = 100, true
	strikeUntil(t, func() { swing(1) }, func() bool { return pet.Dead })
	if pet.Exp >= 1000 || rival.PKCount != 0 || len(pet.Statuses) != 0 || pet.WeaponBroken {
		t.Errorf("寵物死亡：經驗 %d PK %d 狀態 %v 壞物 %v", pet.Exp, rival.PKCount, pet.Statuses, pet.WeaponBroken)
	}
	if swing(5) != 0 {
		t.Error("屍體不應再受傷")
	}
}

// 有一方在安全區時只有攻擊動作：不受傷、不耗箭、不能施法，寵物也會放棄目標。
func TestCompanionFightStopsInSafetyZone(t *testing.T) {
	f := newPetFight(t)
	pet, rival := f.pet, f.rival
	f.toTown(t)
	rival.AccessLevel = gmAccessLevel
	wield(t, f.deps, rival, testBow)
	arrows := give(t, f.deps, rival, testArrow, 10)
	for range 20 {
		f.drain()
		f.combat.processMeleeAttack(rival.SessionID, pet.ID)
		if len(drainSkillTestPackets(rival.Session)) == 0 {
			t.Fatal("安全區仍要有攻擊動作")
		}
	}
	for range 20 {
		f.combat.processRangedAttackForPlayer(rival, pet.ID)
		f.cast(4, pet.ID)
		f.cast(npcIceLanceSkillID, pet.ID)
		f.cast(skillFoeSlayer, pet.ID)
	}
	if packets := f.cast(47, pet.ID); !hasServerMessage(packets, skillMsgCastFail) {
		t.Error("安全區內施放詛咒應失敗")
	}
	if pet.HP != pet.MaxHP || len(pet.Statuses) != 0 || arrows.Count != 10 {
		t.Errorf("安全區：HP %d 狀態 %v 箭 %d", pet.HP, pet.Statuses, arrows.Count)
	}
	pet.AggroTarget = rival.CharID
	if f.compAI.petAttackTarget(pet); pet.AggroTarget != 0 || rival.HP != rival.MaxHP {
		t.Error("寵物在安全區應放棄玩家")
	}
}

// 攻城戰範圍內互打不減傷害；怪物不受影響。
func TestCompanionPvPDamageInCastleWar(t *testing.T) {
	for _, tt := range []struct {
		name string
		war  int32
		want int32
	}{{"平時", 0, 10}, {"攻城戰", 1, 80}, {"別的城在打", 2, 10}} {
		deps := newExemptDeps(t, world.NewState(), tt.war)
		if got := companionPvPDamage(deps, 80, exemptNormalX, exemptY, 4); got != tt.want {
			t.Errorf("%s：%d，應為 %d", tt.name, got, tt.want)
		}
	}
	deps := newExemptDeps(t, world.NewState(), 0)
	for _, tt := range []struct {
		x1, x2 int32
		want   bool
	}{{exemptNormalX, exemptNormalX, false}, {exemptSafetyX, exemptNormalX, true}, {exemptNormalX, exemptSafetyX, true}, {exemptCombatX, exemptCombatX, false}} {
		if got := eitherInSafetyZone(deps, 4, tt.x1, exemptY, tt.x2, exemptY); got != tt.want {
			t.Errorf("(%d,%d) 安全區=%v", tt.x1, tt.x2, got)
		}
	}
	if eitherInSafetyZone(&handler.Deps{}, 4, 0, 0, 0, 0) {
		t.Error("沒有地圖資料時不算安全區")
	}
}

func TestCompanionFightsPlayer(t *testing.T) {
	f := newPetFight(t)
	pet, rival, ws := f.pet, f.rival, f.deps.World
	f.onlySkill(t, 1, "type: 1")
	rival.AC = 10
	attack := func(n int) (low, high int32) {
		low = 1 << 30
		for range n {
			rival.HP, pet.AggroTarget, pet.AttackTimer, pet.MoveTimer = rival.MaxHP, rival.CharID, 0, 9
			f.compAI.petAttackTarget(pet)
			if lost := rival.MaxHP - rival.HP; lost > 0 {
				low, high = min(low, lost), max(high, lost)
			}
			f.drain()
		}
		return low, high
	}

	// 骰面用目前等級 30：(0～29 + 12/2 + 1 + 30/16) ÷ 8 → 1～4
	pet.BaseLevel = 1
	if low, high := attack(1000); low != 1 || high != 4 {
		t.Errorf("30 級寵物傷害 %d～%d，應為 1～4", low, high)
	}
	// 未滿 10 級多 10 點：(0～4 + 1 + 10) ÷ 8 → 1，沒有加成的話是 0
	pet.Level, pet.STR = 5, 0
	if low, high := attack(600); low != 1 || high != 1 {
		t.Errorf("5 級寵物傷害 %d～%d，應為 1", low, high)
	}
	// 固定加成 800 讓骰子的影響變小：(800 + 11～15) ÷ 8 → 101～102
	pet.DamageByWeapon = 800
	if low, high := attack(300); low < 101 || high > 102 {
		t.Errorf("裝了武器的寵物傷害 %d～%d", low, high)
	}
	pet.WeaponBroken = true
	if _, high := attack(100); high < 50 || high > 51 {
		t.Errorf("壞物術後傷害 %d，應減半", high)
	}
	pet.WeaponBroken = false
	rival.AddBuff(&world.ActiveBuff{SkillID: 68, TicksLeft: 100}) // 聖結界
	if _, high := attack(100); high < 50 || high > 51 {
		t.Errorf("聖結界下傷害 %d，應減半", high)
	}
	rival.RemoveBuff(68)
	rival.AbsoluteBarrier = true
	if _, high := attack(60); high != 0 {
		t.Errorf("絕對屏障下受到 %d", high)
	}
	rival.AbsoluteBarrier = false

	// 迴避率只對離得夠遠的遠程攻擊有用
	dex := rival.Dex
	rival.Dex = 220 // 遠距離迴避 100% 以上
	if _, high := attack(60); high == 0 {
		t.Error("近戰不看迴避率")
	}
	pet.Ranged = rangedCompanionReach
	if _, high := attack(60); high == 0 {
		t.Error("貼身時不看迴避率")
	}
	ws.UpdatePetPosition(pet.ID, rival.X+3, rival.Y, 0)
	pet.Ranged = rangedCompanionReach - 1
	if _, high := attack(60); high == 0 {
		t.Error("射程不夠遠的不算遠程攻擊")
	}
	pet.Ranged = rangedCompanionReach
	if _, high := attack(60); high != 0 {
		t.Error("遠程攻擊應被躲開")
	}
	rival.Dex = dex
	if _, high := attack(200); high == 0 {
		t.Error("沒有全躲開時應打中")
	}

	rival.Sleeped = true
	attack(60)
	if rival.Sleeped {
		t.Error("受傷應該醒來")
	}
	if f.owner.PinkName {
		t.Error("寵物打人，主人不應變成粉紅名")
	}

	// 目標不見了就放棄
	for name, lose := range map[string][2]func(){
		"隱身":   {func() { rival.Invisible = true }, func() { rival.Invisible = false }},
		"死亡":   {func() { rival.Dead = true }, func() { rival.Dead = false }},
		"別的副本": {func() { rival.ShowID = 5 }, func() { rival.ShowID = 0 }},
		"黑闇之影": {func() { pet.Statuses[skillDarkness] = 50 }, func() { delete(pet.Statuses, skillDarkness) }},
	} {
		lose[0]()
		pet.AggroTarget = rival.CharID
		if f.compAI.petAttackTarget(pet); pet.AggroTarget != 0 {
			t.Errorf("%s：應放棄目標", name)
		}
		lose[1]()
	}
	for _, id := range []int32{f.owner.CharID, pet.ID, 999999} {
		pet.AggroTarget = id
		if f.compAI.petAttackTarget(pet); pet.AggroTarget != 0 {
			t.Errorf("不應打 %d", id)
		}
	}

	rival.HP, rival.Lawful, f.owner.Lawful = 1, 100, 100
	strikeUntil(t, func() {
		pet.AggroTarget, pet.AttackTimer = rival.CharID, 0
		f.compAI.petAttackTarget(pet)
		f.drain()
	}, func() bool { return rival.Dead })
	if pet.AggroTarget != 0 || f.owner.PKCount != 0 || f.owner.Lawful != 100 || f.owner.PinkName {
		t.Errorf("寵物打死人不算主人 PK：目標 %d PK %d 正義 %d", pet.AggroTarget, f.owner.PKCount, f.owner.Lawful)
	}
}

// 寵物與別人的寵物、召喚獸互打：傷害不減，對方會還手。
func TestCompanionFightsCompanion(t *testing.T) {
	f := newPetFight(t)
	pet, other := f.pet, f.rivalPet
	f.onlySkill(t, 1, "type: 1")
	pet.BaseLevel, pet.DamageByWeapon, other.Status = 1, 100, world.PetStatusDefensive
	attack := func(n int) (most int32) {
		for range n {
			other.HP, pet.AggroTarget, pet.AttackTimer = other.MaxHP, other.ID, 0
			f.compAI.petAttackTarget(pet)
			most = max(most, other.MaxHP-other.HP)
			f.drain()
		}
		return most
	}
	if got := attack(60); got != 108 { // 0 + 12/2 + 1 + 30/16 + 100
		t.Errorf("寵物互打傷害 %d，應為 108", got)
	}
	if other.AggroTarget != pet.ID {
		t.Error("被打的寵物應還手")
	}
	petBody(other).AddDebuff(npcIceLanceSkillID, 100)
	if frozen := petCompanion(other); f.compAI.damageTo(petCompanion(pet), companionFoe(frozen), 80) != 0 || playerDamageToCompanion(f.deps, frozen, 80) != 0 {
		t.Error("凍結中的寵物，畫面上的傷害也要是 0")
	}
	if got := attack(30); got != 0 {
		t.Errorf("凍結中受到 %d", got)
	}
	delete(other.Statuses, npcIceLanceSkillID)

	bolt := f.findSkill(t, func(sk *data.SkillInfo) bool { return dealsDamage(sk) && sk.Target == "attack" && sk.Area > 0 })
	f.onlySkill(t, highWolf, fmt.Sprintf("type: 2, skill_id: %d", bolt.SkillID))
	pet.MP, pet.MaxMP = 30000, 30000
	bystander := f.rival.HP
	if attack(5) == 0 {
		t.Error("寵物的魔法應打得到別人的寵物")
	}
	if f.rival.HP != bystander {
		t.Error("寵物的範圍魔法不應波及旁邊的玩家")
	}
	pet.AggroTarget, pet.AttackTimer = f.rival.CharID, 0
	if f.compAI.petAttackTarget(pet); f.rival.HP == bystander {
		t.Error("寵物的魔法應打得到玩家")
	}

	f.toTown(t)
	f.deps.World.UpdatePetPosition(other.ID, sweepX+1, sweepY+1, 0)
	if attack(10) != 0 || pet.AggroTarget != 0 {
		t.Error("安全區內不應互打")
	}
}

// 玩家互打時，攻擊態勢的寵物會去幫主人。
func TestCompanionJoinsMasterInPvP(t *testing.T) {
	f := newPetFight(t)
	f.pet.Status = world.PetStatusAggressive
	f.owner.HitMod, f.owner.DmgMod, f.owner.BowHitMod, f.owner.BowDmgMod = 200, 50, 200, 50
	f.deps.World.UpdatePosition(f.owner.SessionID, f.rival.X+1, f.rival.Y, f.rival.MapID, 0)
	give(t, f.deps, f.owner, testArrow, 500)
	for name, hit := range map[string]func(){
		"近戰": func() { f.deps.PvP.HandlePvPAttack(f.owner, f.rival) },
		"遠程": func() { f.deps.PvP.HandlePvPFarAttack(f.owner, f.rival) },
	} {
		t.Run(name, func(t *testing.T) {
			f.pet.AggroTarget = 0
			strikeUntil(t, func() { hit(); f.drain() }, func() bool { return f.pet.AggroTarget == f.rival.CharID })
		})
	}
}

func TestPlayerSkillsOnCompanion(t *testing.T) {
	f := newPetFight(t)
	pet, rival, ws := f.pet, f.rival, f.deps.World
	rival.Intel, rival.SP, rival.AttackView = 60, 60, true
	rival.AccessLevel = gmAccessLevel // 附帶狀態必定成功
	summon := f.addSummon(true)
	ws.UpdateSummonPosition(summon.ID, pet.X, pet.Y-1, 0)
	f.owner.HP, f.owner.MaxHP = 30000, 30000
	ws.UpdatePosition(f.owner.SessionID, pet.X-1, pet.Y, pet.MapID, 0)
	ws.UpdateNpcPosition(f.mob.ID, pet.X+1, pet.Y, 0)
	type losses struct{ pet, summon, own, master, mob int32 }
	cast := func(skillID, target int32) losses {
		pet.HP, summon.HP, f.rivalPet.HP, f.owner.HP, f.mob.HP = pet.MaxHP, summon.MaxHP, f.rivalPet.MaxHP, f.owner.MaxHP, f.mob.MaxHP
		clear(pet.Statuses)
		f.cast(skillID, target)
		return losses{pet.MaxHP - pet.HP, summon.MaxHP - summon.HP, f.rivalPet.MaxHP - f.rivalPet.HP, f.owner.MaxHP - f.owner.HP, f.mob.MaxHP - f.mob.HP}
	}

	if packets := f.cast(18, pet.ID); !hasServerMessage(packets, skillMsgCastFail) {
		t.Error("起死回生術對寵物應失敗")
	}

	// 單體魔法：和打怪物同公式的八分之一
	const energyBolt = 4
	raw := 0
	for range 1000 {
		raw += f.deps.Scripting.CalcSkillDamage(f.skill.skillContextOnNpc(rival, petBody(pet), f.deps.Skills.Get(energyBolt))).Damage
	}
	var total int32
	for range 1000 {
		got := cast(energyBolt, pet.ID)
		total += got.pet
		if got.summon+got.own+got.master+got.mob != 0 {
			t.Fatalf("單體魔法波及旁人：%+v", got)
		}
	}
	if want := int32(raw / 8); total < want*85/100 || total > want*105/100 {
		t.Errorf("光箭 1000 次總傷害 %d，應約 %d", total, want)
	}
	if f.rivalPet.AggroTarget != 0 {
		t.Error("主人施法時寵物不會跟著打，只有物理攻擊才會")
	}
	if pet.AggroTarget != rival.CharID {
		t.Error("被魔法打中應還手")
	}

	// 範圍魔法波及玩家、怪物、別人的寵物，不傷自己的；以怪物為目標時不波及寵物
	blast := f.findSkill(t, func(sk *data.SkillInfo) bool {
		return sk.DamageDice > 0 && sk.DamageValue > 0 && sk.Target == "attack" && sk.Area > 1 && sk.SkillID != 17
	})
	if got := cast(blast.SkillID, pet.ID); got.pet == 0 || got.summon == 0 || got.master == 0 || got.mob == 0 || got.own != 0 {
		t.Errorf("範圍魔法 %d：%+v", blast.SkillID, got)
	}
	if got := cast(blast.SkillID, f.owner.CharID); got.pet == 0 || got.summon == 0 || got.master == 0 || got.mob == 0 || got.own != 0 {
		t.Errorf("以玩家為目標的範圍魔法 %d：%+v", blast.SkillID, got)
	}
	if got := cast(blast.SkillID, f.mob.ID); got.pet+got.summon+got.own != 0 || got.mob == 0 {
		t.Errorf("以怪物為目標的範圍魔法不應傷到寵物：%+v", got)
	}
	// 以自己為中心的範圍魔法只打怪物，不會波及別人的寵物
	pet.HP, f.rivalPet.HP, f.mob.HP = pet.MaxHP, f.rivalPet.MaxHP, f.mob.MaxHP
	clear(pet.Statuses)
	f.skill.executeSelfAreaAttackSkill(rival.Session, rival, f.deps.Skills.Get(npcFreezingBlizzardID), ws.GetNearbyPlayersInShow(rival.X, rival.Y, rival.MapID, 0, 0))
	f.drain()
	if pet.HP != pet.MaxHP || len(pet.Statuses) != 0 || f.rivalPet.HP != f.rivalPet.MaxHP || f.mob.HP == f.mob.MaxHP {
		t.Errorf("冰雪颶風：寵物 HP %d 狀態 %v 自己的寵物 HP %d 怪物 HP %d", pet.HP, pet.Statuses, f.rivalPet.HP, f.mob.HP)
	}

	// 附帶狀態
	for _, tt := range []struct{ skill, status int32 }{{30, 30}, {50, 50}, {194, 194}, {192, 192}, {208, 208}, {202, skillSilence}} {
		strikeUntil(t, func() { cast(tt.skill, pet.ID) }, func() bool { return pet.Statuses[tt.status] > 0 })
		if pet.HP == pet.MaxHP {
			t.Errorf("技能 %d 沒有造成傷害", tt.skill)
		}
	}
	// 已經動彈不得的不再加上另一種
	pet.Statuses = map[int32]int{skillShockStun: 100}
	f.cast(192, pet.ID)
	if pet.Statuses[192] != 0 {
		t.Error("暈眩中不應再被束縛")
	}
	clear(pet.Statuses)

	// 吸血
	rival.HP = 100
	if got := cast(28, pet.ID); got.pet == 0 || rival.HP != 100+got.pet {
		t.Errorf("吸血鬼之吻：傷害 %d，HP %d", got.pet, rival.HP)
	}
	// 特殊公式
	pet.MR, rival.MP = 0, 800
	if got := cast(skillFinalBurn, pet.ID); got.pet != 100 {
		t.Errorf("會心一擊傷害 %d，應為 800÷8", got.pet)
	}
	pet.MR, pet.MP, rival.Wis = 0, 8, 100
	drained := cast(skillMindBreak, pet.ID)
	if pet.MP != 3 {
		t.Errorf("心靈破壞應吸走 5 點魔力，剩 %d", pet.MP)
	}
	if dry := cast(skillMindBreak, pet.ID); pet.MP != 3 || drained.pet-dry.pet < 40 {
		t.Errorf("魔力不足時少了精神的傷害：%d，有魔力時 %d", dry.pet, drained.pet)
	}
	rival.HP, rival.MaxHP = 200, 1000
	if got := cast(skillJoyOfPain, pet.ID); got.pet != 20 {
		t.Errorf("疼痛的歡愉傷害 %d，應為損失的 800÷5÷8", got.pet)
	}
	rival.HP, rival.MaxHP = 30000, 30000

	// 三重矢、屠宰者
	wield(t, f.deps, rival, testBow)
	arrows := give(t, f.deps, rival, testArrow, 30)
	pet.HP = pet.MaxHP
	strikeUntil(t, func() { arrows.Count = 30; cast(132, pet.ID) }, func() bool { return pet.HP < pet.MaxHP })
	if arrows.Count != 27 {
		t.Errorf("三重矢用掉 %d 支箭", 30-arrows.Count)
	}
	wield(t, f.deps, rival, testTwoHandSword)
	rival.Equip.Set(world.SlotWeapon, rival.Inv.FindByItemID(testTwoHandSword))
	rival.WeaknessLevel, rival.WeaknessTargetID = 3, pet.ID
	hurt := false
	for range 60 {
		hurt = cast(skillFoeSlayer, pet.ID).pet > 0 || hurt
	}
	if !hurt || len(pet.Statuses) != 0 {
		t.Errorf("屠宰者應造成傷害=%v，不應附帶狀態 %v", hurt, pet.Statuses)
	}

	// 打不到的
	for name, move := range map[string]func(){
		"太遠":   func() { ws.UpdatePetPosition(pet.ID, rival.X+30, rival.Y, 0) },
		"別的副本": func() { ws.UpdatePetPosition(pet.ID, rival.X+1, rival.Y, 0); pet.ShowID = 3 },
	} {
		if move(); cast(energyBolt, pet.ID).pet != 0 {
			t.Errorf("%s：不應打到", name)
		}
	}
	pet.ShowID = 0
	if got := cast(energyBolt, f.rivalPet.ID); got.own != 0 {
		t.Error("攻擊魔法不應打到自己的寵物")
	}
}

func TestPlayerStatusOnCompanion(t *testing.T) {
	f := newPetFight(t)
	pet, rival := f.pet, f.rival
	rival.AccessLevel = gmAccessLevel // 狀態技能必定成功
	f.mob.AgroFamily = 2              // 附近有 NPC 被打就會幫忙
	for _, id := range companionStatuses {
		if id == skillShockStun || id == skillArmorBreak { // 另外測
			continue
		}
		clear(pet.Statuses)
		pet.WeaponBroken = false
		f.cast(id, pet.ID)
		status := id
		if id == skillDarkBlind || id == skillPhantasm {
			status = skillFogOfSleep
		}
		if got := pet.Statuses[status] > 0; got != (id != skillWeaponBreak) || pet.WeaponBroken != (id == skillWeaponBreak) {
			t.Errorf("技能 %d：狀態 %v 壞物 %v", id, pet.Statuses, pet.WeaponBroken)
		}
		wantHeld := slices.Contains([]int32{skillFogOfSleep, skillDarkBlind, skillPhantasm, npcEarthBindSkillID}, id)
		if got := companionHeld(petBody(pet)); got != wantHeld {
			t.Errorf("技能 %d：不能行動=%v", id, got)
		}
	}
	for _, id := range []int32{29, 33, 39, 76, 152, 153, 167} {
		clear(pet.Statuses)
		if packets := f.cast(id, pet.ID); len(pet.Statuses) != 0 || !hasServerMessage(packets, skillMsgCastFail) {
			t.Errorf("技能 %d 對寵物應失敗：%v", id, pet.Statuses)
		}
	}
	if len(f.mob.HateList)+len(f.mob.CompanionHate) != 0 || f.mob.AggroTarget != 0 {
		t.Error("對寵物施法不應引來怪物")
	}

	// 狀態會改變能力
	pet.AC, pet.MR, pet.STR = 10, 40, 20
	pet.Statuses = map[int32]int{56: 100, 183: 100, 193: 100, 47: 100}
	c := petCompanion(pet)
	if c.ac != 10+12+15 || c.strike.str != 15 || c.strike.hit != 30-1 || c.strike.bonus != 30/16-5-6 {
		t.Errorf("狀態中的能力：防禦 %d %+v", c.ac, c.strike)
	}

	// 魔法相消術把別人寵物的狀態全部解除
	pet.WeaponBroken = true
	f.cast(44, pet.ID)
	if len(pet.Statuses) != 0 || pet.WeaponBroken {
		t.Errorf("相消後：%v %v", pet.Statuses, pet.WeaponBroken)
	}

	// 毒咒只變色，不扣血
	pet.HP = pet.MaxHP
	if packets := f.cast(skillPoisonCurse, pet.ID); !hasPoisonPacket(packets, pet.ID, 1) {
		t.Error("毒咒應變成綠色")
	}
	f.companionTick(poisonCurseSecs*statusTicksPerSec - 1)
	if pet.HP != pet.MaxHP || pet.Statuses[skillPoisonCurse] == 0 {
		t.Errorf("毒咒期間：HP %d 狀態 %v", pet.HP, pet.Statuses)
	}
	f.companionTick(1)
	if len(pet.Statuses) != 0 {
		t.Errorf("毒咒到期後：%v", pet.Statuses)
	}

	// 衝擊之暈要拿雙手劍
	rival.Level = 99
	wield(t, f.deps, rival, testTwoHandSword)
	strikeUntil(t, func() { f.cast(skillShockStun, pet.ID) }, func() bool { return pet.Statuses[skillShockStun] > 0 })
	clear(pet.Statuses)

	// 破壞盔甲讓近戰傷害變成 1.58 倍
	armorBreak := &data.SkillInfo{SkillID: skillArmorBreak}
	strikeUntil(t, func() { f.skill.castStatusOnCompanion(rival.Session, rival, armorBreak, petCompanion(pet)); f.drain() },
		func() bool { return pet.Statuses[skillArmorBreak] > 0 })
	if got := armorBreakDamage(petBody(pet), 100, "sword"); got != 158 {
		t.Errorf("破壞盔甲後 %d，應為 158", got)
	}
	if got := armorBreakDamage(petBody(pet), 100, "bow"); got != 100 {
		t.Errorf("弓箭不受影響：%d", got)
	}
}

// 主人可以治療、解除自己寵物的狀態，不能對牠下咒；別人的寵物只能下咒，不能治療。
func TestMasterCuresCompanion(t *testing.T) {
	f := newPetFight(t)
	mine, rival := f.rivalPet, f.rival
	for _, tt := range []struct {
		skill  int32
		before map[int32]int
		left   int
	}{
		{9, map[int32]int{skillPoisonCurse: 50, 47: 50}, 1},
		{37, map[int32]int{skillPoisonCurse: 50, 47: 50}, 1},
		{44, map[int32]int{skillPoisonCurse: 50, 47: 50, skillShockStun: 50}, 0},
	} {
		mine.Statuses, mine.WeaponBroken = tt.before, true
		f.cast(tt.skill, mine.ID)
		if len(mine.Statuses) != tt.left || mine.WeaponBroken != (tt.skill != 44) {
			t.Errorf("技能 %d 之後：%v %v", tt.skill, mine.Statuses, mine.WeaponBroken)
		}
	}
	clear(mine.Statuses)
	f.cast(47, mine.ID)
	if len(mine.Statuses) != 0 || len(rival.ActiveBuffs) != 0 {
		t.Error("不應對自己的寵物或自己下咒")
	}

	heal := f.findSkill(t, func(sk *data.SkillInfo) bool {
		return sk.Type&skillTypeHeal != 0 && sk.DamageDice > 0 && sk.Target == "buff"
	})
	average := func() int32 {
		var total int32
		for range 200 {
			mine.HP = 1
			f.cast(heal.SkillID, mine.ID)
			total += mine.HP - 1
		}
		return total / 200
	}
	normal := average()
	mine.Statuses = map[int32]int{skillPolluteWater: 100}
	if polluted := average(); normal == 0 || polluted < normal*4/10 || polluted > normal*6/10 {
		t.Errorf("污濁之水下平均治療 %d，平常 %d", polluted, normal)
	}
	mine.HP = mine.MaxHP - 1
	if f.cast(heal.SkillID, mine.ID); mine.HP != mine.MaxHP {
		t.Error("治療不應超過上限")
	}
	mine.HP, mine.ShowID = 1, 4
	if f.cast(heal.SkillID, mine.ID); mine.HP != 1 {
		t.Error("不應治療別的副本的寵物")
	}

	f.pet.HP, rival.HP = 1, 1
	f.cast(heal.SkillID, f.pet.ID)
	if f.pet.HP != 1 || rival.HP != 1 {
		t.Errorf("對別人的寵物施放治療應沒有作用：寵物 %d 自己 %d", f.pet.HP, rival.HP)
	}
}

func TestShockStunTargetsCompanion(t *testing.T) {
	f := newPetFight(t)
	stun := f.deps.Skills.Get(skillShockStun)
	invalid := func(p *world.PlayerInfo, id int32) bool {
		return f.skill.shockStunInvalidTargetBeforeConsume(p, stun, id)
	}
	if invalid(f.rival, f.pet.ID) {
		t.Error("身邊別人的寵物是有效目標")
	}
	if !invalid(f.rival, f.rivalPet.ID) {
		t.Error("自己的寵物不是有效目標")
	}
	f.pet.ShowID = 2
	if !invalid(f.rival, f.pet.ID) {
		t.Error("別的副本不是有效目標")
	}
	f.pet.ShowID = 0
	f.deps.World.UpdatePetPosition(f.pet.ID, f.rival.X+4, f.rival.Y, 0)
	if !invalid(f.rival, f.pet.ID) {
		t.Error("太遠不是有效目標")
	}
}

// 暈眩、凍結、睡眠中的寵物不攻擊也不移動，到期後恢復；主人換地圖時仍會跟過去。
func TestHeldCompanionDoesNotAct(t *testing.T) {
	f := newCompanionField(t)
	pet, mob := f.pet, f.mob
	pet.Status = world.PetStatusAggressive
	for _, id := range slices.Concat(sleepStatuses, holdStatuses) {
		pet.AggroTarget, pet.AttackTimer, pet.Statuses = mob.ID, 0, map[int32]int{id: 11}
		mob.HP = mob.MaxHP
		f.companionTick(10)
		if mob.HP != mob.MaxHP || pet.Statuses[id] != 1 {
			t.Errorf("狀態 %d 中不應攻擊：剩 %d", id, pet.Statuses[id])
		}
	}
	pet.HP, pet.STR, pet.DamageByWeapon = pet.MaxHP, 30, 100
	f.companionTick(200)
	if mob.HP == mob.MaxHP {
		t.Error("到期後應恢復攻擊")
	}

	sum := f.addSummon(true)
	sum.Status, sum.AggroTarget = world.SummonAggressive, mob.ID
	summonBody(sum).AddDebuff(skillShockStun, 11)
	mob.HP, pet.Status = mob.MaxHP, world.PetStatusRest
	f.companionTick(10)
	if mob.HP != mob.MaxHP || sum.Statuses[skillShockStun] != 1 {
		t.Error("暈眩中的召喚獸不應攻擊")
	}
	pet.Statuses, pet.Status = map[int32]int{skillShockStun: 500}, world.PetStatusAggressive
	pet.ShowID = 7
	f.companionTick(1)
	if pet.ShowID != f.owner.ShowID {
		t.Error("動彈不得時仍要跟主人換地方")
	}

	sum.Statuses, sum.WeaponBroken = map[int32]int{47: 100}, true
	woundCompanion(f.deps, summonCompanion(sum), mob.ID, 999999)
	if !sum.Dead || len(sum.Statuses) != 0 || sum.WeaponBroken {
		t.Errorf("召喚獸倒下：%v 狀態 %v", sum.Dead, sum.Statuses)
	}
}

func TestMonsterAfflictsCompanion(t *testing.T) {
	f := newPetFight(t)
	pet, mob, ai := f.pet, f.mob, f.npcAI
	mob.Level, mob.Intel, mob.MP = 90, 60, 30000
	cast := func(id int32) bool {
		used := ai.useSkillOnCompanion(mob, petCompanion(pet), scripting.AICommand{Type: "skill", SkillType: 2, SkillID: int(id)})
		f.drain()
		return used
	}
	for _, tt := range []struct{ skill, status int32 }{
		{47, 47}, {56, 56}, {skillPoisonCurse, skillPoisonCurse}, {skillShockStun, skillShockStun}, {npcEarthBindSkillID, npcEarthBindSkillID},
		{skillFogOfSleep, skillFogOfSleep}, {skillDarkBlind, skillFogOfSleep}, {skillSilence, skillSilence},
	} {
		f.deps.World.UpdateNpcPosition(mob.ID, pet.X+1, pet.Y, 0)
		clear(pet.Statuses)
		strikeUntil(t, func() {
			if tt.skill == skillDarkBlind { // 射程 0，直接套用
				ai.afflictCompanion(mob, petCompanion(pet), f.deps.Skills.Get(tt.skill), nil)
			} else if !cast(tt.skill) {
				t.Fatalf("技能 %d 沒有用成", tt.skill)
			}
		}, func() bool { return pet.Statuses[tt.status] > 0 })
	}
	clear(pet.Statuses)
	strikeUntil(t, func() { cast(skillPoisonCurse) }, func() bool { return pet.Statuses[skillPoisonCurse] == poisonCurseSecs*statusTicksPerSec })
	strikeUntil(t, func() { cast(skillWeaponBreak) }, func() bool { return pet.WeaponBroken })
	if pet.HP != pet.MaxHP {
		t.Error("狀態技能不應扣血")
	}
	for _, id := range []int32{29, 33, 39, 153, 167} {
		if cast(id) {
			t.Errorf("技能 %d 對寵物沒有作用，應改成普攻", id)
		}
	}

	// 成功率看等級與魔防
	clear(pet.Statuses)
	mob.Level, mob.Intel, pet.MR = 1, 3, 250
	for range 100 {
		cast(47)
	}
	if len(pet.Statuses) != 0 {
		t.Error("魔防夠高時不應中招")
	}
	mob.Level, pet.Level = 1, 50 // 50 + (1-50)×2 < 0
	for range 100 {
		cast(skillShockStun)
	}
	if len(pet.Statuses) != 0 {
		t.Error("等級差太多時衝擊之暈不應成功")
	}
}

// 寵物會用自己的緩速術、弱化術、疾病術。
func TestCompanionCastsCurses(t *testing.T) {
	f := newPetFight(t)
	pet, mob, rival, other := f.pet, f.mob, f.rival, f.rivalPet
	pet.Level, pet.AddInt, pet.MP, pet.MaxMP = 99, 60, 30000, 30000
	other.Status = world.PetStatusRest
	attack := func(target int32) {
		pet.AggroTarget, pet.AttackTimer, pet.MP = target, 0, pet.MaxMP
		f.compAI.petAttackTarget(pet)
		f.drain()
	}
	for _, id := range companionCurses {
		f.onlySkill(t, highWolf, fmt.Sprintf("type: 2, skill_id: %d", id))
		f.deps.World.UpdatePetPosition(pet.ID, mob.X-1, mob.Y, 0)
		mob.ActiveDebuffs, mob.EraseImmune, mob.HP = nil, false, mob.MaxHP
		strikeUntil(t, func() { attack(mob.ID) }, func() bool { return mob.HasDebuff(id) })
		if mob.HP != mob.MaxHP {
			t.Errorf("技能 %d 不應扣血", id)
		}

		mob.ActiveDebuffs, mob.EraseImmune = nil, true
		for range 60 {
			attack(mob.ID)
		}
		if mob.HasDebuff(id) != (id != 29) {
			t.Errorf("免疫緩速的怪物中了技能 %d：%v", id, mob.HasDebuff(id))
		}

		f.deps.World.UpdatePosition(rival.SessionID, pet.X, pet.Y+1, pet.MapID, 0)
		f.deps.World.UpdatePetPosition(other.ID, pet.X-1, pet.Y, 0)
		rival.AbsoluteBarrier = true
		for range 60 {
			attack(rival.CharID)
		}
		if rival.HasBuff(id) {
			t.Errorf("絕對屏障中了技能 %d", id)
		}
		rival.AbsoluteBarrier = false
		strikeUntil(t, func() { attack(rival.CharID) }, func() bool { return rival.HasBuff(id) })

		for range 60 {
			attack(other.ID)
		}
		if got := other.Statuses[id] > 0; got != (id != 29) {
			t.Errorf("別人的寵物中了技能 %d：%v", id, got)
		}
	}
	// 魔法封印讓下一次施法失敗，改成普攻
	mob.ActiveDebuffs, mob.EraseImmune = nil, false
	pet.Statuses[skillSilence] = 100
	attack(mob.ID)
	if len(mob.ActiveDebuffs) != 0 || pet.Statuses[skillSilence] != 0 {
		t.Errorf("封印中施法：怪物 %v 寵物 %v", mob.ActiveDebuffs, pet.Statuses)
	}
	// 1 級時要靠道具加的智力才過得了魔防
	f.onlySkill(t, highWolf, "type: 2, skill_id: 47")
	pet.Level, mob.MR = 1, 20
	strikeUntil(t, func() { attack(mob.ID) }, func() bool { return mob.HasDebuff(47) })
	mob.ActiveDebuffs, pet.AddInt = nil, 0
	for range 60 {
		attack(mob.ID)
	}
	if len(mob.ActiveDebuffs) != 0 {
		t.Error("沒有加智力時不應成功")
	}
	// 魔防夠高就擋得住
	pet.Level, pet.AddInt, mob.MR = 99, 60, 1000
	for range 60 {
		attack(mob.ID)
	}
	if len(mob.ActiveDebuffs) != 0 {
		t.Error("魔防夠高時不應中招")
	}
}

func TestCompanionFullBody(t *testing.T) {
	f := newCompanionField(t)
	tmpl := *f.deps.Npcs.Get(highWolf)
	c := petCompanion(f.pet)
	if c.fullBody(nil).Size != "" {
		t.Error("沒有 NPC 表時不應補資料")
	}
	if body := c.fullBody(f.deps.Npcs); body.Size != tmpl.Size || body.FireRes != tmpl.FireRes || body.UndeadType != tmpl.UndeadType {
		t.Errorf("模板資料 %+v", body)
	}
	f.pet.NpcID = -1
	if c := petCompanion(f.pet); c.fullBody(f.deps.Npcs).Size != "" {
		t.Error("查不到模板時不應補資料")
	}
}
