package system

import (
	"github.com/l1jgo/server/internal/world"
)

// ---------- Shared utilities ----------

const (
	defaultNpcAttackMillis = 2000 // 模板沒有攻擊速度的怪物
	defaultNpcMoveMillis   = 800  // 模板沒有移動速度的怪物
	minNpcAttackTicks      = 3
	minNpcMoveTicks        = 2
)

// npcAttackTicks 把一次攻擊或施法的毫秒數換成 tick，計入加速、緩速與風之枷鎖
// （Java: L1NpcInstance.calcSleepTime）。
func npcAttackTicks(npc *world.NpcInfo, millis int) int {
	millis = npc.SpeedAdjusted(millis)
	if npc.HasDebuff(167) {
		millis += millis / 4
	}
	return max(minNpcAttackTicks, millis/world.TickMillis)
}

func setNpcAtkCooldown(npc *world.NpcInfo) {
	millis := int(npc.AtkSpeed)
	if millis <= 0 {
		millis = defaultNpcAttackMillis
	}
	setNpcActionCooldown(npc, npcAttackTicks(npc, millis))
}

func setNpcAtkMagicCooldown(npc *world.NpcInfo) { setNpcMagicCooldown(npc, int(npc.AtkMagicSpeed)) }

func setNpcSubMagicCooldown(npc *world.NpcInfo) { setNpcMagicCooldown(npc, int(npc.SubMagicSpeed)) }

func setNpcMagicCooldown(npc *world.NpcInfo, millis int) {
	if millis <= 0 {
		setNpcAtkCooldown(npc)
		return
	}
	if npc.Behavior.Brave { // 攻擊與移動的二段加速已經算在速度裡，施法沒有
		millis -= millis / 4
	}
	setNpcActionCooldown(npc, npcAttackTicks(npc, millis))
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
