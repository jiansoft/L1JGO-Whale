package system

import (
	"slices"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

const (
	chaoticLawful int32 = -1000 // 正義值低於這個數字，連被動的怪物也會主動攻擊
	npcKurtz      int32 = 45600 // 克特：看到王族、黑暗妖精與變身的玩家就會攻擊
	gfxBalrogAlly int32 = 6034  // 友好度任務的變身：炎魔陣營的怪物不會攻擊
	gfxYaheeAlly  int32 = 6035  // 友好度任務的變身：火焰之影陣營的怪物不會攻擊
	classPrince   int16 = 0
	classElf      int16 = 2
	classWizard   int16 = 3
	classDarkElf  int16 = 4
	classIllusion int16 = 6
	npcAbandonedA int32 = 46070 // 被拋棄的魔族
	npcAbandonedB int32 = 46072
)

// arenaMaps 是競技場地圖，裡面的怪物會攻擊所有人。
var arenaMaps = []int16{88, 91, 92, 95, 98}

// classGfx 是各職業男女角色的外型編號，索引即 NpcBehavior.AttacksGfx 的職業代號。
var classGfx = [][]int32{{0, 1}, {48, 61}, {37, 138}, {734, 1186}, {2786, 2796}}

// npcAttacksOnSight 回報怪物看到這名玩家時會不會主動攻擊（Java: L1MonsterInstance.searchTarget）。
func npcAttacksOnSight(npc *world.NpcInfo, p *world.PlayerInfo) bool {
	b := &npc.Behavior
	if npc.Docile || p.Invisible && !b.SeesInvisible {
		return false
	}
	if npc.Impl == "L1Guardian" { // 妖精森林的守護神趕走其他種族，也追殺殺過同族的妖精
		return p.ClassType != classElf || p.ElfWantedTicks > 0
	}
	if slices.Contains(arenaMaps, npc.MapID) {
		return true
	}
	gfx, poly := handler.PlayerGfx(p), p.TempCharGfx > 0
	if npc.NpcID == npcKurtz && (poly || p.ClassType == classPrince || p.ClassType == classDarkElf) {
		return true
	}
	if npcFriendly(npc, p, gfx) {
		return false
	}
	if !npc.Agro && !b.AttacksPoly && len(b.AttacksGfx) == 0 {
		return p.Lawful < chaoticLawful
	}
	if poly && b.AttacksPoly || !poly && npc.Agro {
		return true
	}
	return slices.ContainsFunc(b.AttacksGfx, func(want int32) bool {
		if want >= 0 && int(want) < len(classGfx) {
			return slices.Contains(classGfx[want], gfx)
		}
		return want == gfx
	})
}

// npcFriendly 回報玩家與怪物是不是同一個陣營：友好度同邊，或是穿著該陣營的任務變身。
func npcFriendly(npc *world.NpcInfo, p *world.PlayerInfo, gfx int32) bool {
	karma, level := npc.Behavior.Karma, karmaLevel(p.Karma)
	switch {
	case karma < 0 && (level >= 1 || gfx == gfxBalrogAlly):
		return true
	case karma > 0 && (level <= -1 || gfx == gfxYaheeAlly):
		return true
	}
	return gfx == gfxYaheeAlly && (npc.NpcID == npcAbandonedA || npc.NpcID == npcAbandonedB)
}
