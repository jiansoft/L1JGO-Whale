package system

import (
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// doorNpcID 是門在 NPC 表裡的編號，命中與傷害照它的能力算（Java: L1DoorInstance.DOOR_NPC_ID）。
const doorNpcID int32 = 81158

// gateBody 把門當成 NPC 來算命中與傷害。
func gateBody(door *world.DoorInfo) *world.NpcInfo {
	return &world.NpcInfo{
		ID: door.ID, NpcID: doorNpcID, Impl: "L1Door", Level: 1, Size: "large",
		X: door.X, Y: door.Y, MapID: door.MapID, HP: door.HP, MaxHP: door.MaxHP,
	}
}

// breakable 判斷門打不打得壞：血是 0 或 1 的打不壞，倒下的不用再打（Java: L1DoorInstance.onAction、L1SkillUse）。
func breakable(door *world.DoorInfo) bool { return door != nil && door.MaxHP > 1 && !door.Dead }

// attackGate 用武器攻擊城門（Java: L1DoorInstance.onAction）。
func (s *CombatSystem) attackGate(player *world.PlayerInfo, door *world.DoorInfo, ranged bool) {
	if !breakable(door) || !s.canPhysicalAttackReachTarget(player, door.MapID, door.X, door.Y) ||
		!inReach(player, door.X, door.Y, ranged, s.deps.Items) {
		return
	}
	player.Heading = CalcHeading(player.X, player.Y, door.X, door.Y)
	nearby := s.deps.World.GetNearbyPlayersAt(door.X, door.Y, door.MapID)
	body := gateBody(door)
	if ranged {
		gfx := handler.ArrowGfx(player, handler.FindArrow(player, s.deps))
		arrow, ok := takeArrow(s.deps, player)
		if !ok {
			return
		}
		damage := braveAuraDamage(player, int32(shotAtNpc(s.deps, player, body, arrow).Attack().Damage))
		for _, viewer := range nearby {
			handler.SendArrowAttackPacket(viewer.Session, player.CharID, door.ID, damage, player.Heading, gfx, player.X, player.Y, door.X, door.Y)
		}
		damageGate(s.deps, door, damage)
		return
	}
	strike, weaponType := meleeOnNpc(player, body, s.deps.Items)
	damage, effect := swing(player, strike, weaponType, door.ID, 0, nearby)
	damage = braveAuraDamage(player, damage)
	for _, viewer := range nearby {
		handler.SendMeleeAttackPacket(viewer.Session, player.CharID, door.ID, damage, player.Heading, effect)
	}
	damageGate(s.deps, door, damage)
}

// damageGate 扣門的血，看得到的人跟著看到裂開或倒下；倒下後可以通行（Java: L1DoorInstance.receiveDamage）。
func damageGate(deps *handler.Deps, door *world.DoorInfo, damage int32) {
	if damage <= 0 {
		return
	}
	before := door.DmgStatus
	door.ReceiveDamage(damage)
	if door.DmgStatus != before {
		handler.BroadcastDoorDamage(door, deps)
	}
}

// executeAttackSkillOnGate 用攻擊魔法打城門；起死回生術這類機率魔法沒有效果。
func (s *SkillSystem) executeAttackSkillOnGate(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, door *world.DoorInfo) {
	if !breakable(door) || door.MapID != player.MapID || chebyshevDist(player.X, player.Y, door.X, door.Y) > attackSkillReach(skill)+2 {
		return
	}
	if skill.SkillID == skillTurnUndead || !s.canSkillReachTarget(player, skill, door.MapID, door.X, door.Y) {
		s.sendCastFail(sess)
		return
	}
	player.Heading = CalcHeading(player.X, player.Y, door.X, door.Y)
	if skill.SkillID == 132 { // 三重矢
		for range 3 {
			s.deps.Combat.ExecuteRangedAttackOnNpc(player, door.ID)
		}
		return
	}
	result := s.skillDamageOnNpc(player, gateBody(door), skill)
	damage := int32(result.Damage * max(1, result.HitCount))
	gfx := skill.CastGfx
	if gfx <= 0 {
		gfx = int32(skill.ActionID)
	}
	useType := byte(6)
	if skill.Area > 0 {
		useType = 8
	}
	for _, viewer := range s.deps.World.GetNearbyPlayersAt(door.X, door.Y, door.MapID) {
		handler.SendUseAttackSkill(viewer.Session, player.CharID, door.ID, int16(damage), player.Heading, gfx, useType, player.X, player.Y, door.X, door.Y)
	}
	damageGate(s.deps, door, damage)
}
