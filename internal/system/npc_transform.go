package system

import (
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// transformNpc 讓血量歸零的怪物變成另一種怪物繼續戰鬥，回報是否變身。
// 變身前的樣子不給經驗也不掉寶，仇恨會留著（Java: L1NpcInstance.transform）。
func transformNpc(npc *world.NpcInfo, nearby []*world.PlayerInfo, deps *handler.Deps) bool {
	next := npc.Behavior.TransformID
	if next == 0 || deps == nil || deps.Npcs == nil {
		return false
	}
	tmpl := deps.Npcs.Get(next)
	if tmpl == nil || tmpl.HP <= 0 {
		return false
	}
	if gfx := npc.Behavior.TransformGfx; gfx > 0 {
		handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(npc.ID, gfx))
	}
	npc.ApplyTemplate(tmpl, deps.SprTable)
	npc.PolyOriginalGfxID = 0 // 中了變形術也一起蓋掉，到期時不能換回舊外型
	delete(npc.ActiveDebuffs, handler.SkillShapeChange)
	npc.ElementalFallDownAttr = 0 // 抗性已經換成新模板的，到期時不能再加回來
	delete(npc.ActiveDebuffs, skillElementalFallDown)
	npc.MobSkillUseCounts, npc.MobSkillDelayTicks, npc.MobSkillTypeDelayTicks = nil, nil, nil
	npc.Teleported = false
	for _, viewer := range nearby {
		handler.SendChangeShape(viewer.Session, npc.ID, npc.GfxID, 0)
		sendNpcPack(viewer.Session, npc)
	}
	handler.BroadcastToPlayers(nearby, handler.BuildHpMeter(npc.ID, 100))
	return true
}

// updateMimic 讓變形怪在鎖定玩家時變成對方的樣子，沒有目標時變回來（Java: L1MonsterInstance.onDoppel）。
func (s *NpcAISystem) updateMimic(npc *world.NpcInfo, target *world.PlayerInfo) {
	switch {
	case !npc.Behavior.Mimics || npc.Mimicking == (target != nil) || npc.PolyOriginalGfxID != 0:
		return
	case target != nil:
		weapon := byte(data.ActSwordWalk)
		if target.ClassType == classIllusion {
			weapon = data.ActAxeWalk
		}
		npc.Mimic(target.Name, target.ClassID, weapon, s.deps.SprTable)
	default:
		tmpl := s.deps.Npcs.Get(npc.NpcID)
		if tmpl == nil {
			return
		}
		npc.RestoreLook(tmpl, s.deps.SprTable)
	}
	for _, viewer := range s.npcNearbyPlayersLikeJava(npc) {
		handler.SendChangeName(viewer.Session, npc.ID, npc.NameID)
		handler.SendChangeShape(viewer.Session, npc.ID, npc.GfxID, npc.WeaponStatus)
	}
}

const (
	npcTeleportGfx  int32 = 169
	npcTeleportCost int32 = 10
)

// npcTeleportToTarget 讓會瞬移的怪物跳到打不到的目標身邊（Java: L1NpcInstance.onTarget、nearTeleport）。
// 第一次在 4～14 格就會跳；之後要在 7～14 格、魔力夠，而且每走一步只有兩成機率。
func (s *NpcAISystem) npcTeleportToTarget(npc *world.NpcInfo, target *world.PlayerInfo) bool {
	if !npc.Behavior.Teleports || npc.MoveSpeed <= 0 || npc.MoveTimer > 0 || npc.AttackTimer > 0 || s.deps.MapData == nil {
		return false
	}
	dist := chebyshev32(npc.X, npc.Y, target.X, target.Y)
	if dist <= int32(npc.Ranged) || dist >= 15 {
		return false
	}
	first := !npc.Teleported && dist > 3
	again := dist > 6 && npc.MP >= npcTeleportCost && world.RandInt(100) < 20
	if !first && !again {
		return false
	}
	start := world.RandInt(8)
	for i := range 8 {
		h := (start + i) % 8
		x, y := target.X+npcHeadingDX[h], target.Y+npcHeadingDY[h]
		if !s.deps.MapData.IsPassablePoint(npc.MapID, x, y) || s.world.OccupantAt(x, y, npc.MapID) > 0 {
			continue
		}
		handler.BroadcastToPlayers(s.npcNearbyPlayersLikeJava(npc), handler.BuildSkillEffect(npc.ID, npcTeleportGfx))
		s.npcTeleport(npc, npc.MapID, x, y, calcNpcHeading(x, y, target.X, target.Y))
		npc.MP = max(npc.MP-npcTeleportCost, 0)
		npc.Teleported = true
		npc.MoveTimer = calcNpcMoveTicks(npc)
		return true
	}
	return false
}
