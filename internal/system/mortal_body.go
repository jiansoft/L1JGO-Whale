package system

import (
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 致命身軀（龍騎士）：受到任何傷害都可能彈一點回去，原本的傷害照算（l1j-tw L1PcInstance.receiveDamage）。
const (
	skillMortalBody  int32 = 191
	mortalBodyChance       = 10
	mortalBodyDamage       = 30
)

// hitter 是造成傷害的人：玩家、怪物，或寵物與召喚獸，最多一個不是 nil。
type hitter struct {
	player *world.PlayerInfo
	npc    *world.NpcInfo
	pet    *companion
}

// hurtPlayerBy 讓 p 承受 by 造成的傷害。火牢、立方與陷阱沒有人可以彈，直接用 hurtPlayer。
func hurtPlayerBy(deps *handler.Deps, p *world.PlayerInfo, damage int32, by hitter) {
	recoils := damage > 0 && p.HP > 0 && p != by.player && p.HasBuff(skillMortalBody) && statusRoll(100) < mortalBodyChance
	hurtPlayer(deps, p, damage) // 先扣血再彈，兩個人都有致命身軀時才不會一直彈下去
	if recoils {
		mortalBodyRecoil(deps, p, by)
	}
}

// mortalBodyRecoil 讓打中 p 的人受傷；可能因此倒下。
func mortalBodyRecoil(deps *handler.Deps, p *world.PlayerInfo, by hitter) {
	nearby := deps.World.GetNearbyPlayersInShow(p.X, p.Y, p.MapID, 0, p.ShowID)
	switch {
	case by.player != nil:
		handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(by.player.CharID, actionHurt))
		recoilPlayer(deps, by.player, p, mortalBodyDamage)
	case by.npc != nil:
		handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(by.npc.ID, actionHurt))
		recoilNpc(deps, by.npc, p, mortalBodyDamage, nearby)
	case by.pet != nil:
		handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(by.pet.id, actionHurt))
		woundCompanion(deps, by.pet, p.CharID, mortalBodyDamage)
	}
}

// recoilPlayer 讓 attacker 承受從 target 彈回來的傷害。
func recoilPlayer(deps *handler.Deps, attacker, target *world.PlayerInfo, damage int32) {
	if damage == 0 || attacker.Dead || attacker.HP <= 0 {
		return
	}
	hurtPlayerBy(deps, attacker, damage, hitter{player: target})
	handler.SendHpUpdate(attacker.Session, attacker)
	if attacker.HP <= 0 {
		deps.Death.KillPlayerBy(attacker, target)
	}
}

// recoilNpc 讓怪物承受從 target 彈回來的傷害。
func recoilNpc(deps *handler.Deps, npc *world.NpcInfo, target *world.PlayerInfo, damage int32, nearby []*world.PlayerInfo) {
	if damage == 0 || npc.Dead || npcDamageBlockedBySkm0LikeJava(npc) {
		return
	}
	npc.HP = max(0, npc.HP-damage)
	AddPlayerHateLikeJava(deps.World, npc, target, damage)
	handler.BroadcastToPlayers(nearby, handler.BuildHpMeter(npc.ID, int16(npc.HP*100/max(npc.MaxHP, 1))))
	if npc.HP == 0 {
		handleNpcDeath(npc, target, nearby, deps)
	}
}
