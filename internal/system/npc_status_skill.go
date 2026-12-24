package system

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

const (
	skillPoisonCurse   int32 = 11  // 毒咒
	skillTamingMonster int32 = 36  // 迷魅術
	skillFogOfSleep    int32 = 66  // 沉睡之霧
	skillEraseMagic    int32 = 153 // 魔法消除

	skillMummyCurse     int32 = 33   // 木乃伊的詛咒，還沒發作
	skillMummyParalysis int32 = 4001 // 木乃伊的詛咒，已經麻痺

	undeadHealHurts  = 1 // 治癒術會傷害的不死系
	undeadHealImmune = 3 // 治癒術無效的不死系

	maxStatusChance     = 90  // 狀態技能的成功率上限
	stunChancePerLevel  = 2   // 衝擊之暈每差 1 級增減的成功率
	defaultStatusSecs   = 64  // 技能沒有設定持續時間時
	darknessChaseRange  = 2   // 中了黑闇之影的怪物，目標在這個距離以外就追不到
	statusTicksPerSec   = 5   // 1 秒 = 5 ticks
	gmAccessLevel       = 200 // 施放狀態技能必定成功的 GM 權限
	manaDrainBase       = 5
	manaDrainRandomSpan = 10
)

// npcNeverHurt 回報 NPC 是否不會受傷。商人、傳送師、倉庫管理員這類 NPC 的血量本來就是 0，
// 被範圍攻擊掃到不能當成打倒（Java: 只有怪物、守衛、塔、門等類別實作 receiveDamage）。
func npcNeverHurt(npc *world.NpcInfo) bool {
	switch npc.Impl {
	case "L1Merchant", "L1Teleporter", "L1Housekeeper", "L1Dwarf", "L1Npc", "L1Quest", "L1Board", "L1AuctionBoard",
		"L1Signboard", "L1FieldObject", "L1Furniture", "L1Effect", "L1Crown", "L1DragonPortal", "L1Doll":
		return true
	}
	return false
}

// rollNpcStatus 擲骰決定狀態技能是否對怪物生效。不論成敗，挨了咒語的怪物都會醒來，
// 魔法消除也會跟著解除（l1j-tw L1SkillUse.runSkill）。
func (s *SkillSystem) rollNpcStatus(caster *world.PlayerInfo, npc *world.NpcInfo, skill *data.SkillInfo) bool {
	return npcStatusLands(s.deps.World, caster, npc, skill)
}

func npcStatusLands(ws *world.State, caster *world.PlayerInfo, npc *world.NpcInfo, skill *data.SkillInfo) bool {
	if npcImmuneToPlayer(caster, npc) || shockStunNpcProbabilityTargetFailure(npc) ||
		npc.EraseImmune && blockedByEraseImmune(skill.SkillID) {
		return false
	}
	landed := caster.AccessLevel >= gmAccessLevel || statusRoll(100) < npcStatusChance(caster, npc, skill)
	if skill.SkillID != skillEraseMagic {
		npc.RemoveDebuff(skillEraseMagic)
	}
	if skill.SkillID != skillFogOfSleep && npc.Sleeped {
		BreakNpcSleep(npc, ws)
	}
	return landed
}

// npcStatusChance 是狀態技能對怪物的成功率（%），公式依技能分成三類（l1j-tw L1Magic.calcProbability）。
func npcStatusChance(caster *world.PlayerInfo, npc *world.NpcInfo, skill *data.SkillInfo) int {
	switch skill.SkillID {
	case skillArmorBreak:
		return armorBreakChance(caster, npc.Level)
	case skillConfusion, skillBoneBreak: // 不看等級與抗魔
		return joltChance()
	}
	chance := rawStatusChance(playerStatusCaster(caster), int(npc.Level), npc.CurrentMR(), skill)
	if skill.SkillID == skillTamingMonster {
		chance = chance * tamingBonus(npc) / 100
	}
	return min(chance, maxStatusChance)
}

// tamingBonus 是迷魅術成功率的倍率（%），怪物傷得越重越容易成功。
func tamingBonus(npc *world.NpcInfo) int {
	switch {
	case npc.HP < npc.MaxHP/4:
		return 130
	case npc.HP < npc.MaxHP/2:
		return 120
	case npc.HP < npc.MaxHP*3/4:
		return 110
	}
	return 100
}

// statusChance 是狀態技能對怪物、寵物與召喚獸的成功率（%），mr 是目標的魔防。
func statusChance(caster statusCaster, targetLevel, mr int, skill *data.SkillInfo) int {
	return min(rawStatusChance(caster, targetLevel, mr, skill), maxStatusChance)
}

// rawStatusChance 是還沒有套用上限的成功率，玩家對狀態的耐性要在套用上限之前扣掉。
func rawStatusChance(caster statusCaster, targetLevel, mr int, skill *data.SkillInfo) int {
	levelDiff := caster.level - targetLevel
	if skill.SkillID == skillShockStun { // 衝擊之暈只看等級差，不看魔防
		return skill.ProbabilityValue + levelDiff*stunChancePerLevel + caster.bonus
	}
	dice := skill.ProbabilityDice
	if dice <= 0 { // l1j-tw 沒有設定機率骰的技能：暗黑盲咒、岩牢
		return max(50+levelDiff*5+caster.intel*2-mr, 5)
	}
	roll := func(times, extra int) int {
		sum := caster.bonus
		for range max(1, times) {
			sum += world.RandInt(dice) + 1 + extra
		}
		return sum
	}

	switch skill.SkillID {
	case 133, 152, 153, 157, 161, 167, 173, 174: // 精靈的狀態技能只看等級差，不看魔防
		return dice*levelDiff/10 + skill.ProbabilityValue + caster.bonus
	case 183, 188, 193: // 龍騎士的狀態技能：魔力蓋過魔防就會成功
		if roll(caster.power, skill.ProbabilityValue) >= mr {
			return 100
		}
		return 0
	}
	return roll(caster.power+caster.adjust, 0) - mr
}

// npcStatusTargets 是狀態技能會影響到的怪物。沉睡之霧、集體緩速術會波及目標周圍看得到的怪物。
func (s *SkillSystem) npcStatusTargets(caster *world.PlayerInfo, npc *world.NpcInfo, skill *data.SkillInfo) []*world.NpcInfo {
	targets := []*world.NpcInfo{npc}
	if skill.Area <= 0 {
		return targets
	}
	for _, other := range s.deps.World.GetNearbyNpcsInShow(npc.X, npc.Y, npc.MapID, npc.ShowID) {
		if other == npc || other.Dead || other.Impl != "L1Monster" || npcBlocksSkillTargetLikeJava(other, skill.SkillID) {
			continue
		}
		if chebyshevDist(npc.X, npc.Y, other.X, other.Y) <= int32(skill.Area) &&
			s.canSkillReachTarget(caster, skill, other.MapID, other.X, other.Y) {
			targets = append(targets, other)
		}
	}
	return targets
}

// castNpcStatus 對目標（範圍技能包含周圍的怪物）各自擲骰，成功的交給 apply；全部失敗時告訴施法者。
func (s *SkillSystem) castNpcStatus(sess *net.Session, caster *world.PlayerInfo, skill *data.SkillInfo, npc *world.NpcInfo, nearby []*world.PlayerInfo, apply func(target *world.NpcInfo, seconds int)) {
	seconds := cmp.Or(max(0, skill.BuffDuration), defaultStatusSecs)
	landed := false
	for _, target := range s.npcStatusTargets(caster, npc, skill) {
		if !s.rollNpcStatus(caster, target, skill) {
			continue
		}
		landed = true
		apply(target, seconds)
		s.showNpcSkillEffect(target, skill, nearby)
		s.deps.Log.Info(fmt.Sprintf("狀態技能  施法者=%s  NPC=%s  技能=%s  持續=%d秒", caster.Name, target.Name, skill.Name, seconds))
	}
	if !landed {
		s.sendCastFail(sess)
	}
}

// markNpcStatus 施放只需要記下狀態的技能，效果由讀取狀態的地方計算。
func (s *SkillSystem) markNpcStatus(sess *net.Session, caster *world.PlayerInfo, skill *data.SkillInfo, npc *world.NpcInfo, nearby []*world.PlayerInfo) {
	s.castNpcStatus(sess, caster, skill, npc, nearby, func(target *world.NpcInfo, seconds int) {
		target.AddDebuff(skill.SkillID, seconds*statusTicksPerSec)
	})
}

// showNpcSkillEffect 在怪物身上播放技能特效。
func (s *SkillSystem) showNpcSkillEffect(npc *world.NpcInfo, skill *data.SkillInfo, nearby []*world.PlayerInfo) {
	if skill.CastGfx > 0 {
		handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(npc.ID, skill.CastGfx))
	}
}

// setNpcSpeed 對怪物施加加速或緩速。兩者互相抵銷：緩速中的怪物被加速只會恢復普通速度，反之亦然。
func setNpcSpeed(npc *world.NpcInfo, skillID int32, seconds int, nearby []*world.PlayerInfo) {
	same, opposite := world.NpcSlowSkills, world.NpcHasteSkills
	if slices.Contains(opposite, skillID) {
		same, opposite = opposite, same
	}
	cancelled := npc.HasAnyDebuff(opposite)
	for _, id := range slices.Concat(same, opposite) {
		npc.RemoveDebuff(id)
	}
	if !cancelled {
		npc.AddDebuff(skillID, seconds*statusTicksPerSec)
	}
	broadcastNpcSpeed(npc, seconds, nearby)
}

// broadcastNpcSpeed 告訴客戶端怪物目前的速度，動作才會跟著變快變慢。
func broadcastNpcSpeed(npc *world.NpcInfo, seconds int, nearby []*world.PlayerInfo) {
	state := npc.SpeedState()
	if state == world.NpcSpeedNormal {
		seconds = 0
	}
	for _, viewer := range nearby {
		sendSpeedPacket(viewer.Session, npc.ID, state, uint16(seconds))
	}
}

// manaDrainAmount 是魔力奪取一次能吸走的魔力：5～14 加智力的一半。
func manaDrainAmount(caster *world.PlayerInfo) int32 {
	return int32(manaDrainBase + world.RandInt(manaDrainRandomSpan) + int(caster.Intel)/2)
}

// drainNpcMana 魔力奪取：吸走怪物 5～14 加智力一半的魔力，怪物會記仇。
func (s *SkillSystem) drainNpcMana(sess *net.Session, caster *world.PlayerInfo, npc *world.NpcInfo) {
	before := npc.MP
	gained := npc.DrainMana(manaDrainAmount(caster))
	AddPlayerHateLikeJava(s.deps.World, npc, caster, before-npc.MP)
	caster.MP = min(caster.MP+gained, caster.MaxMP)
	sendMpUpdate(sess, caster)
}

// healNpc 對怪物施放治癒術：一部分不死系會受傷，一部分沒有作用，其他怪物會補血。
func (s *SkillSystem) healNpc(sess *net.Session, caster *world.PlayerInfo, skill *data.SkillInfo, npc *world.NpcInfo, nearby []*world.PlayerInfo) {
	s.showNpcSkillEffect(npc, skill, nearby)
	heal := int32(s.deps.Scripting.CalcHeal(skill.DamageValue, skill.DamageDice, skill.DamageDiceCount, int(caster.Intel), int(caster.Lawful), 10))
	heal = applyNpcMagicHealingModifiersLikeJava(npc, heal)
	switch {
	case npc.Impl != "L1Monster" || npc.UndeadType == undeadHealImmune:
		return
	case npc.UndeadType == undeadHealHurts:
		s.applySelfAreaSkillDamageToNpcNoVisual(sess, caster, skill, npc, heal, nearby)
		return
	}
	npc.HP = max(1, min(npc.HP+heal, npc.MaxHP))
	handler.BroadcastToPlayers(nearby, handler.BuildHpMeter(npc.ID, int16(int64(npc.HP)*100/int64(max(1, npc.MaxHP)))))
}

// cureNpc 解掉怪物身上的指定狀態（解毒術、聖潔之光）。
func (s *SkillSystem) cureNpc(npc *world.NpcInfo, skillIDs ...int32) {
	for _, id := range skillIDs {
		if !npc.HasDebuff(id) {
			continue
		}
		npc.RemoveDebuff(id)
		if id == skillMummyCurse { // 還沒發作的詛咒只有灰色外觀，不能走到期流程，那會讓牠真的麻痺
			handler.BroadcastToPlayers(nearbyNpcViewersFromState(s.deps.World, npc, npc.X, npc.Y, npc.MapID), handler.BuildPoison(npc.ID, 0))
			continue
		}
		removeNpcDebuffEffect(npc, id, s.deps.World)
	}
}

// cancelNpcStatus 解除怪物身上可以被魔法相消術解除的狀態（Java: CANCELLATION）。
func (s *SkillSystem) cancelNpcStatus(npc *world.NpcInfo, nearby []*world.PlayerInfo) {
	if !s.changeCancelledLook(npc, nearby) {
		return
	}
	speed, morphed := npc.SpeedState(), npc.PolyOriginalGfxID != 0
	maps.DeleteFunc(npc.ActiveDebuffs, func(skillID int32, _ int) bool {
		return !s.deps.Scripting.IsNonCancellable(int(skillID))
	})
	clearNpcCancellationState(npc)
	handler.BroadcastToPlayers(nearby, handler.BuildPoison(npc.ID, 0)) // 毒色、灰色
	if speed != npc.SpeedState() {
		broadcastNpcSpeed(npc, 0, nearby)
	}
	if morphed {
		for _, viewer := range nearby {
			handler.SendChangeShape(viewer.Session, npc.ID, npc.GfxID, 0)
		}
	}
}

// resetNpcStatus 清掉怪物身上所有狀態，用在重生與復活。
func resetNpcStatus(npc *world.NpcInfo) {
	npc.ActiveDebuffs = nil
	clearNpcCancellationState(npc)
	npc.PoisonAttackerSID = 0
}

// darknessBlocksChase 回報怪物是否因為黑闇之影而追不到目標，追不到就放棄牠
// （l1j-tw L1NpcInstance.moveDirection）。
func darknessBlocksChase(npc *world.NpcInfo, target *world.PlayerInfo) bool {
	if !darknessHides(npc, target.X, target.Y) {
		return false
	}
	RemoveHateTarget(npc, target.SessionID)
	npc.AggroTarget = 0
	npc.WanderDist = 0
	return true
}

func darknessHides(npc *world.NpcInfo, x, y int32) bool {
	return npc.HasDebuff(skillDarkness) && chebyshev32(npc.X, npc.Y, x, y) >= darknessChaseRange
}

// revealBuriedNpcs 讓畫面內、距離 reach 格以內潛在地下的怪物現身。
func (s *SkillSystem) revealBuriedNpcs(caster *world.PlayerInfo, reach int32) {
	for _, npc := range s.deps.World.GetNearbyNpcsInShow(caster.X, caster.Y, caster.MapID, caster.ShowID) {
		if !npc.Dead && npc.HiddenStatus == world.NpcHiddenSink && chebyshevDist(caster.X, caster.Y, npc.X, npc.Y) <= reach {
			npcAppearOnGroundLikeJava(npc, s.deps.World, caster)
		}
	}
}

// npcLook 是 NPC 的外型，name 空白代表名字不變。
type npcLook struct {
	gfx  int32
	name string
}

// cancelledLook 是中了魔法相消術會變成另一種樣子的 NPC。
type cancelledLook struct {
	look     npcLook
	back     string // 再中一次會變回來，這是變回來時的名字；空白代表變不回來
	heals    bool   // 每次變化都補滿血
	lookOnly bool   // 只換外型，不受其他解除效果影響
}

const (
	npcUnicorn      int32 = 45640 // 獨角獸
	gfxDarkUnicorn  int32 = 2332  // 中了魔法相消術的獨角獸，只有這個樣子才會掉寶
	nameDarkUnicorn       = "$2103"
)

// cancelledLooks 來自 l1j-tw L1BuffUtil 的 CANCELLATION。
var cancelledLooks = map[int32]cancelledLook{
	npcUnicorn: {look: npcLook{gfxDarkUnicorn, nameDarkUnicorn}, back: "$2488", heals: true},
	71092:      {look: npcLook{gfx: 1314}, lookOnly: true}, // 調查員
	81209:      {look: npcLook{gfx: 4310}, lookOnly: true}, // 羅伊
	81352:      {look: npcLook{gfx: 148, name: "$6068"}},   // 歐姆民兵
}

// changeCancelledLook 讓特定 NPC 中了魔法相消術後換外型，回傳是否還要繼續解除其他狀態。
func (s *SkillSystem) changeCancelledLook(npc *world.NpcInfo, nearby []*world.PlayerInfo) bool {
	change, ok := cancelledLooks[npc.NpcID]
	if !ok || s.deps.Npcs == nil || npc.PolyOriginalGfxID != 0 {
		return true
	}
	tmpl := s.deps.Npcs.Get(npc.NpcID)
	switch {
	case tmpl == nil:
		return true
	case npc.GfxID == tmpl.GfxID:
		npc.GfxID, npc.NameID = change.look.gfx, cmp.Or(change.look.name, npc.NameID)
	case change.back != "" && npc.GfxID == change.look.gfx:
		npc.GfxID, npc.NameID = tmpl.GfxID, change.back
	default:
		return !change.lookOnly
	}
	if change.heals {
		npc.HP = npc.MaxHP
		handler.BroadcastToPlayers(nearby, handler.BuildHpMeter(npc.ID, 100))
	}
	for _, viewer := range nearby {
		handler.SendChangeShape(viewer.Session, npc.ID, npc.GfxID, 0)
		handler.SendChangeName(viewer.Session, npc.ID, npc.NameID)
	}
	return !change.lookOnly
}

// keepsTreasure 回報打倒這隻怪物是否拿不到寶物：獨角獸要先中魔法相消術（Java: L1MonsterInstance.distributeDrop）。
func keepsTreasure(npc *world.NpcInfo) bool {
	return npc.NpcID == npcUnicorn && npc.GfxID != gfxDarkUnicorn
}
