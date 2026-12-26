package system

import (
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

const (
	skillCounterBarrier  int32 = 91
	counterBarrierChance       = 25 // 等級相同時擋下的機率（%），每高一級多 1，每低一級少 1
	actionHurt                 = 2  // 受傷的動作
)

// counterBarrierBlocks 擲骰決定反擊屏障有沒有擋下打中 target 的近戰（l1j-tw L1Magic.calcProbability）。
// 擋下的那一擊完全沒有效果，拿什麼武器都擋得住；會不會彈回去見 counterBarrierDamage。
func counterBarrierBlocks(target *world.PlayerInfo, attackerLevel int) bool {
	if !target.HasBuff(skillCounterBarrier) {
		return false
	}
	chance := counterBarrierChance + int(target.Level) - attackerLevel + 2*target.InitBonus.MagicHit
	return target.AccessLevel >= gmAccessLevel || statusRoll(100) < min(chance, maxStatusChance)
}

// counterBarrierBlocksPlayer 擲骰決定 target 的反擊屏障有沒有擋下 attacker 用武器打的這一下；拿弓或鐵手甲打的擋不了。
func counterBarrierBlocksPlayer(attacker, target *world.PlayerInfo, items *data.ItemTable) bool {
	return !holdsRangedWeapon(attacker, items) && counterBarrierBlocks(target, int(attacker.Level))
}

// counterBarrierDamage 是反擊屏障彈回去的傷害，拿雙手劍才有（l1j-tw L1Attack.calcCounterBarrierDamage）。
func counterBarrierDamage(target *world.PlayerInfo, items *data.ItemTable) int32 {
	wpn := target.Equip.Weapon()
	if wpn == nil {
		return 0
	}
	info := items.Get(wpn.ItemID)
	if info == nil || info.Type != "tohandsword" {
		return 0
	}
	return max(0, int32(info.DmgLarge+int(wpn.EnchantLvl)+info.DmgMod)*2)
}

// counterPlayer 讓近戰被 target 的反擊屏障擋下的玩家受傷。
func counterPlayer(deps *handler.Deps, attacker, target *world.PlayerInfo, nearby []*world.PlayerInfo) {
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(attacker.CharID, actionHurt))
	damage := counterBarrierDamage(target, deps.Items)
	if damage == 0 || attacker.Dead {
		return
	}
	hurtPlayer(deps, attacker, damage)
	handler.SendHpUpdate(attacker.Session, attacker)
	if attacker.HP <= 0 {
		deps.Death.KillPlayerBy(attacker, target)
	}
}

// counterNpc 讓近戰被 target 的反擊屏障擋下的怪物受傷。
func counterNpc(deps *handler.Deps, npc *world.NpcInfo, target *world.PlayerInfo, nearby []*world.PlayerInfo) {
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(npc.ID, actionHurt))
	damage := counterBarrierDamage(target, deps.Items)
	if damage == 0 || npcDamageBlockedBySkm0LikeJava(npc) {
		return
	}
	npc.HP = max(0, npc.HP-damage)
	AddPlayerHateLikeJava(deps.World, npc, target, damage)
	handler.BroadcastToPlayers(nearby, handler.BuildHpMeter(npc.ID, int16(npc.HP*100/max(npc.MaxHP, 1))))
	if npc.HP == 0 {
		handleNpcDeath(npc, target, nearby, deps)
	}
}
