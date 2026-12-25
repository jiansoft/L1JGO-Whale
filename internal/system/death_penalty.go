package system

import (
	"fmt"

	"github.com/l1jgo/server/internal/core/event"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// applyDeathPenalty 依序處理掉落、扣經驗與 PK（Java: L1PcInstance.Death.run）。
// pk 表示這次死亡要算在 killer 頭上。
func (s *DeathSystem) applyDeathPenalty(victim, killer *world.PlayerInfo, pk bool) {
	if mapDeathPenaltyEnabled(victim.MapID, s.deps) {
		novice := NoviceProtected(victim, killer, s.deps)
		if !novice {
			s.dropItems(victim, pk)
		}
		// 攻城戰範圍內照樣掉落，但不扣經驗也不算 PK
		if !inCastleWar(victim, s.deps) {
			if !novice && applyDeathExpPenalty(victim, s.deps) {
				victim.GresValid = true
				victim.ExpRes = 1
			}
			forgivePK(victim)
			if pk {
				s.countPK(killer, victim)
			}
		}
	}
	if pk {
		s.finishPvPKill(killer, victim)
	}
}

const elfWantedTicks = 24 * 60 * 60 * statusTicksPerSec // 殺了同族的妖精，守護神記得 24 小時

// killedByNpc 讓玩家被 NPC 打倒：死在警衛手上多抵一次 PK，死在妖精森林的守護神手上不再被牠們追殺（Java: L1PcInstance.Death）。
func killedByNpc(deps *handler.Deps, victim *world.PlayerInfo, npc *world.NpcInfo) {
	switch npc.Impl {
	case "L1Guard":
		victim.PKCount = max(0, victim.PKCount-1)
		victim.WantedTicks = 0
	case "L1Guardian":
		victim.ElfWantedTicks = 0
	}
	deps.Death.KillPlayer(victim, npc.Name)
}

// forgivePK 死亡抵掉一次 PK 並解除通緝。
func forgivePK(victim *world.PlayerInfo) {
	victim.PKCount = max(0, victim.PKCount-1)
	victim.WantedTicks = 0
	victim.Dirty = true
}

// countPK 記錄兇手的 PK 次數、通緝與正義值；受害者是紅名或粉紅名時不算。
func (s *DeathSystem) countPK(killer, victim *world.PlayerInfo) {
	if victim.Lawful < 0 || victim.PinkName {
		return
	}
	killer.WantedTicks = s.deps.Scripting.GetPKTimers().WantedTicks
	if killer.ClassType == classElf && victim.ClassType == classElf {
		killer.ElfWantedTicks = elfWantedTicks
	}
	counted := killer.Lawful < 30000
	if counted {
		killer.PKCount++
	}
	killer.Lawful = s.deps.Scripting.CalcPKLawfulPenalty(int(killer.Level), killer.Lawful).NewLawful
	killer.Dirty = true

	handler.SendLawful(killer.Session, killer.CharID, killer.Lawful)
	for _, other := range s.deps.World.GetNearbyPlayersInShow(killer.X, killer.Y, killer.MapID, killer.SessionID, killer.ShowID) {
		handler.SendLawful(other.Session, killer.CharID, killer.Lawful)
	}
	handler.SendPlayerStatus(killer.Session, killer)

	limit := s.deps.Scripting.GetPKThresholds()
	if killer.PKCount >= limit.Warning && killer.PKCount < limit.Punish {
		handler.SendRedMessage(killer.Session, 551, fmt.Sprint(killer.PKCount), fmt.Sprint(limit.Punish))
	}
	if counted && killer.PKCount >= limit.Punish {
		sentenceToHell(killer)
	}
	s.deps.Log.Info(fmt.Sprintf("PK 擊殺  擊殺者=%s  受害者=%s  PK次數=%d  正義值=%d  善惡值=%d", killer.Name, victim.Name, killer.PKCount, killer.Lawful, killer.Karma))
}

// finishPvPKill 解除兇手的粉紅名、發出擊殺事件與公告。
func (s *DeathSystem) finishPvPKill(killer, victim *world.PlayerInfo) {
	if killer.PinkName {
		killer.PinkName = false
		killer.PinkNameTicks = 0
		handler.SendPinkName(killer.Session, killer.CharID, 0)
		for _, other := range s.deps.World.GetNearbyPlayersInShow(killer.X, killer.Y, killer.MapID, killer.SessionID, killer.ShowID) {
			handler.SendPinkName(other.Session, killer.CharID, 0)
		}
	}
	if s.deps.Bus != nil {
		event.Emit(s.deps.Bus, event.PlayerKilled{
			KillerCharID: killer.CharID,
			VictimCharID: victim.CharID,
			MapID:        victim.MapID,
			X:            victim.X,
			Y:            victim.Y,
		})
	}
	s.broadcastKillMessage(killer, victim)
}

// dropItems 依正義值決定死者掉落幾件道具，任何死因都適用。
func (s *DeathSystem) dropItems(victim *world.PlayerInfo, pk bool) {
	reason := reasonDeathDrop
	if pk {
		reason = reasonPKDrop
	}
	for range s.deps.Scripting.CalcDeathItemDrop(victim.Lawful) {
		s.dropOneItem(victim, reason)
	}
}

// dropOneItem 隨機選擇一個物品從受害者背包掉落到地面。
func (s *DeathSystem) dropOneItem(victim *world.PlayerInfo, reason string) {
	if len(victim.Inv.Items) == 0 {
		return
	}

	idx := world.RandInt(len(victim.Inv.Items))
	item := victim.Inv.Items[idx]

	if item.ItemID == world.AdenaItemID {
		return
	}

	itemInfo := s.deps.Items.Get(item.ItemID)
	if itemInfo == nil || !itemInfo.Tradeable {
		return
	}
	// 封印道具不可掉落，否則別人撿走就等於轉移
	if item.Bless >= 128 {
		return
	}

	// 召喚寵物或魔法娃娃中的道具不掉落
	if itemInUseMessage(s.deps.World, victim.CharID, item.ObjectID) != 0 {
		return
	}

	// 脫裝備
	if item.Equipped {
		slot := s.deps.Equip.FindEquippedSlot(victim, item)
		if slot != world.SlotNone {
			s.deps.Equip.UnequipSlot(victim.Session, victim, slot)
		}
	}

	dropCount := int32(1)
	if item.Stackable && item.Count > 0 {
		dropCount = item.Count
	}

	// 血盟小屋範圍內不自動消失，與一般丟棄相同
	inHouse := s.deps.Houses != nil && s.deps.Houses.FindHouseAt(victim.X, victim.Y, victim.MapID) != nil
	gndItem := &world.GroundItem{
		ID:         item.ObjectID,
		ItemID:     item.ItemID,
		Count:      dropCount,
		EnchantLvl: item.EnchantLvl,
		Item:       cloneInventoryItemForGround(item, dropCount),
		Name:       itemInfo.Name,
		GrdGfx:     itemInfo.GrdGfx,
		X:          victim.X,
		Y:          victim.Y,
		MapID:      victim.MapID,
		ShowID:     victim.ShowID,
		TTL:        groundItemTTL(s.deps),
		NoExpire:   inHouse,
	}
	// 先扣背包並存檔，再讓道具出現在地上；存檔失敗就不掉落（崩潰後以舊存檔重放會變成兩份）
	victim.Inv.RemoveItem(item.ObjectID, dropCount)
	if err := saveInventoriesNow(s.deps, victim); err != nil {
		victim.Inv.Items = append(victim.Inv.Items, item)
		s.deps.Log.Error("死亡掉落前存檔失敗，取消掉落", zap.String("角色", victim.Name), zap.Error(err))
		return
	}
	s.deps.ItemFlow.Record(victim, reason, "")
	s.deps.World.AddGroundItem(gndItem)
	victim.Dirty = true
	handler.SendRemoveInventoryItem(victim.Session, item.ObjectID)
	handler.SendWeightUpdate(victim.Session, victim)

	nearby := s.deps.World.GetNearbyPlayersInShow(victim.X, victim.Y, victim.MapID, 0, victim.ShowID)
	for _, viewer := range nearby {
		handler.SendDropItem(viewer.Session, gndItem)
	}

	handler.SendServerMessageStr(victim.Session, 638, itemInfo.Name)

	s.deps.Log.Info(fmt.Sprintf("死亡掉落物品  受害者=%s  道具=%s  數量=%d", victim.Name, itemInfo.Name, dropCount))
}

// broadcastKillMessage 全伺服器廣播 PvP 擊殺訊息。
// Java: S_GreenMessage — 受害者等級 ≥ KillMessageLevel 時觸發。
// 訊息包含殺手名稱、武器名稱與強化等級。
func (s *DeathSystem) broadcastKillMessage(killer, victim *world.PlayerInfo) {
	minLevel := s.deps.Config.Gameplay.KillMessageLevel
	if minLevel <= 0 {
		return // 功能關閉
	}
	if int(victim.Level) < minLevel {
		return
	}

	// 組裝武器資訊
	weaponName := "空手"
	enchantLvl := 0
	if wpn := killer.Equip.Weapon(); wpn != nil {
		if info := s.deps.Items.Get(wpn.ItemID); info != nil {
			weaponName = info.Name
			enchantLvl = int(wpn.EnchantLvl)
		}
	}

	// Java 格式：\\f3殺人公告:\\f2☆★強者\\f3【殺手】使用武器【+N武器名】\\f2將☆★可憐的弱者\\f3【受害者】\\f2給打趴在地上★☆
	msg := fmt.Sprintf("\\f3殺人公告:\\f2☆★強者\\f3【%s】使用武器【+%d %s】\\f2將☆★可憐的弱者\\f3【%s】\\f2給打趴在地上★☆",
		killer.Name, enchantLvl, weaponName, victim.Name)

	data := handler.BuildGreenMessage(msg)
	s.deps.World.AllPlayers(func(p *world.PlayerInfo) {
		p.Session.Send(data)
	})
}
