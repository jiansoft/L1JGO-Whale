package system

import (
	"fmt"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 妖精森林的守護神（Java: L1GuardianInstance）：妖精空手敲打可以得到材料，其他種族靠近會被攻擊。
const (
	npcArachne int32 = 70846 // 芮克妮
	npcEnt     int32 = 70848 // 安特
	npcPan     int32 = 70850 // 潘

	itemMushroomJuice int32 = 40499 // 蘑菇汁
	itemArachneWeb    int32 = 40503 // 芮克妮的網
	itemEntBark       int32 = 40505 // 安特之樹皮
	itemEntFruit      int32 = 40506 // 安特的水果
	itemEntBranch     int32 = 40507 // 安特之樹枝
	itemPanMane       int32 = 40519 // 潘的鬃毛

	guardianRefill = 10 * time.Minute // Java: GDropItemTime
)

// guardianGift 是敲打一次可能得到的材料，低於 below 且不低於 from 的百分比擲骰才給。
type guardianGift struct {
	item, count int32
	from, below int
}

// guardianGifts 由上而下給完一種才給下一種；stock 是每次補滿的數量。
var guardianGifts = map[int32][]struct {
	guardianGift
	stock int32
}{
	npcEnt: {
		{guardianGift{itemEntBark, 1, 49, 60}, 8},
		{guardianGift{itemEntBranch, 6, 24, 40}, 66},
		{guardianGift{itemEntFruit, 1, 84, 90}, 1},
	},
	npcPan: {{guardianGift{itemPanMane, 5, 0, 25}, 30}},
}

// guardianEmptyChat 是材料給完時說的話。
var guardianEmptyChat = map[int32]string{npcEnt: "$822", npcPan: "$824"}

// guardianTrades 是玩家交給守護神後，敲打時全部換成另一種道具的材料。
var guardianTrades = map[int32]struct{ from, to int32 }{
	npcArachne: {itemEntBranch, itemArachneWeb},
	npcEnt:     {itemMushroomJuice, itemEntBark},
}

// harvestGuardian 處理妖精空手敲打守護神。
func harvestGuardian(deps *handler.Deps, player *world.PlayerInfo, npc *world.NpcInfo, now time.Time) {
	trade, trades := guardianTrades[npc.NpcID]
	if count := npc.Fed[trade.from]; trades && count > 0 && npc.Stock[trade.to] <= 0 {
		if giveFromGuardian(deps, player, npc, trade.to, count) {
			npc.Fed[trade.from] = 0
		}
		return
	}
	gifts := guardianGifts[npc.NpcID]
	if len(gifts) == 0 {
		if trades {
			guardianRefuse(deps, player, trade.from)
		}
		return
	}
	if guardianEmpty(npc) && !now.Before(npc.RefillAt) {
		npc.Stock = make(map[int32]int32)
		for _, g := range gifts {
			npc.Stock[g.item] = g.stock
		}
	}
	roll := world.RandInt(100)
	for _, g := range gifts {
		if npc.Stock[g.item] <= 0 {
			continue
		}
		if roll < g.from || roll >= g.below {
			guardianRefuse(deps, player, trade.from)
			return
		}
		if giveFromGuardian(deps, player, npc, g.item, g.count) {
			npc.Stock[g.item] -= g.count
			if guardianEmpty(npc) {
				npc.RefillAt = now.Add(guardianRefill)
			}
		}
		return
	}
	if roll >= 39 && roll < 80 {
		handler.BroadcastToPlayers(deps.World.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID),
			buildNpcChatPacket(npc.ID, 0, guardianEmptyChat[npc.NpcID]))
		return
	}
	guardianRefuse(deps, player, trade.from)
}

func guardianEmpty(npc *world.NpcInfo) bool {
	for _, g := range guardianGifts[npc.NpcID] {
		if npc.Stock[g.item] > 0 {
			return false
		}
	}
	return true
}

func giveFromGuardian(deps *handler.Deps, player *world.PlayerInfo, npc *world.NpcInfo, itemID, count int32) bool {
	item, ok := deps.ItemCreate.GiveItem(player.Session, player, itemID, count)
	if !ok {
		return false
	}
	name := item.Name
	if count > 1 {
		name = fmt.Sprintf("%s (%d)", name, count)
	}
	handler.SendServerMessageArgs(player.Session, 143, npc.Name, name) // %0 給你 %1
	return true
}

// guardianRefuse 提示玩家需要的材料不足。潘不收材料，沒有提示。
func guardianRefuse(deps *handler.Deps, player *world.PlayerInfo, itemID int32) {
	if info := deps.Items.Get(itemID); info != nil {
		handler.SendServerMessageStr(player.Session, 337, info.Name)
	}
}

// tickGuardianAI 攻擊看得到的非妖精玩家與殺過同族的妖精，沒有目標時在附近走動。
// 有目標後和一般怪物用同一套攻擊流程（Java 都是 L1NpcInstance.onTarget），安特才會把闖入者變成妖魔。
func (s *NpcAISystem) tickGuardianAI(npc *world.NpcInfo) {
	if npc.AggroTarget == 0 {
		for _, p := range s.nearbyNpcViewersAt(npc, npc.X, npc.Y, npc.MapID) {
			if !npcAttacksOnSight(npc, p) || p.Dead || p.AccessLevel >= gmAccessLevel {
				continue
			}
			npc.AggroTarget = p.SessionID
			s.broadcastGuardianWarning(npc, p)
			break
		}
	}
	if npc.AggroTarget != 0 {
		s.tickMonsterAI(npc)
		return
	}
	tickNpcPoison(npc, s.world, s.deps)
	asleep := npc.Paralyzed || npc.Sleeped
	tickNpcDebuffs(npc, s.world, s.deps)
	if !asleep && !npc.Dead {
		s.tickNpcRandomWalk(npc)
	}
}

// broadcastGuardianWarning 警告闖入者，或殺過同族的妖精。
func (s *NpcAISystem) broadcastGuardianWarning(npc *world.NpcInfo, target *world.PlayerInfo) {
	chatType, text := byte(2), "$804" // 妖精以外的人，珍惜生命的話就快點離開。
	if target.ClassType == classElf {
		chatType, text = 1, "$815" // 殺害同族的人，要用自己的血償還。
	}
	handler.BroadcastToPlayers(s.nearbyNpcViewersAt(npc, npc.X, npc.Y, npc.MapID), buildNpcChatPacket(npc.ID, chatType, text))
}
