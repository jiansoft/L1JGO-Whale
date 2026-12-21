package system

import (
	"github.com/l1jgo/server/internal/world"
)

// ---------- Shared utilities ----------

func setNpcAtkCooldown(npc *world.NpcInfo) {
	atkCooldown := 10
	if npc.AtkSpeed > 0 {
		atkCooldown = int(npc.AtkSpeed) / 200
		if atkCooldown < 3 {
			atkCooldown = 3
		}
	}
	// Java L1NpcInstance.java:2629-2633：WIND_SHACKLE(167) 對 NPC ATTACK_SPEED/MAGIC_SPEED +25% sleepTime。
	if npc.HasDebuff(167) {
		atkCooldown += atkCooldown / 4
	}
	setNpcActionCooldown(npc, atkCooldown)
}

func setNpcAtkMagicCooldown(npc *world.NpcInfo) {
	if npc.AtkMagicSpeed <= 0 {
		setNpcAtkCooldown(npc)
		return
	}
	cooldown := int(npc.AtkMagicSpeed) / 200
	if cooldown < 3 {
		cooldown = 3
	}
	if npc.HasDebuff(167) {
		cooldown += cooldown / 4
	}
	setNpcActionCooldown(npc, cooldown)
}

func setNpcSubMagicCooldown(npc *world.NpcInfo) {
	if npc.SubMagicSpeed <= 0 {
		setNpcAtkCooldown(npc)
		return
	}
	cooldown := int(npc.SubMagicSpeed) / 200
	if cooldown < 3 {
		cooldown = 3
	}
	if npc.HasDebuff(167) {
		cooldown += cooldown / 4
	}
	setNpcActionCooldown(npc, cooldown)
}

func setNpcActionCooldown(npc *world.NpcInfo, cooldown int) {
	npc.AttackTimer = cooldown
	if npc.MoveTimer < cooldown {
		npc.MoveTimer = cooldown
	}
}

func (s *NpcAISystem) setNpcMobSkillTypeTwoCooldownLikeJava(npc *world.NpcInfo, skillID int) {
	if s != nil && s.deps != nil && s.deps.Skills != nil {
		if skill := s.deps.Skills.Get(int32(skillID)); skill != nil &&
			skill.Target == "attack" && skillID != mobSkillTurnUndeadID {
			setNpcAtkMagicCooldown(npc)
			return
		}
	}
	setNpcSubMagicCooldown(npc)
}

func chebyshev32(x1, y1, x2, y2 int32) int32 {
	dx := x1 - x2
	dy := y1 - y2
	if dx < 0 {
		dx = -dx
	}
	if dy < 0 {
		dy = -dy
	}
	if dy > dx {
		return dy
	}
	return dx
}

var npcHeadingDX = [8]int32{0, 1, 1, 1, 0, -1, -1, -1}
var npcHeadingDY = [8]int32{-1, -1, 0, 1, 1, 1, 0, -1}

func calcNpcHeading(sx, sy, tx, ty int32) int16 {
	ddx := tx - sx
	ddy := ty - sy
	if ddx > 0 {
		ddx = 1
	} else if ddx < 0 {
		ddx = -1
	}
	if ddy > 0 {
		ddy = 1
	} else if ddy < 0 {
		ddy = -1
	}
	for i := int16(0); i < 8; i++ {
		if npcHeadingDX[i] == ddx && npcHeadingDY[i] == ddy {
			return i
		}
	}
	return 0
}
