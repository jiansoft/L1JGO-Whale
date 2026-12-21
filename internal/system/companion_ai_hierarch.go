package system

import (
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)
// ========================================================================
//  Hierarch AI（隨身祭司）
// ========================================================================

func (s *CompanionAISystem) tickHierarchs() {
	ws := s.world
	var toRemove []int32

	ws.AllHierarchs(func(h *world.HierarchInfo) {
		master := ws.GetByCharID(h.OwnerCharID)
		if master == nil || master.Dead || master.Invisible {
			toRemove = append(toRemove, h.ID)
			return
		}

		// 計時器倒數
		if h.TimerTicks > 0 {
			h.TimerTicks--
			if h.TimerTicks <= 0 {
				toRemove = append(toRemove, h.ID)
				return
			}
		}

		// 冷卻計時器遞減
		if h.MoveTimer > 0 {
			h.MoveTimer--
		}
		if h.BuffTimer > 0 {
			h.BuffTimer--
		}

		// MP 自然恢復（每 5 ticks = 1 秒，回復 1 MP）
		if h.MP < h.MaxMP && h.TimerTicks%5 == 0 {
			h.MP++
		}

		// 跨地圖 → 瞬移
		if h.MapID != master.MapID {
			s.hierarchTeleportToMaster(h, master)
			return
		}

		// 跟隨主人
		dist := chebyshev32(h.X, h.Y, master.X, master.Y)

		// 距離過遠 → 瞬移
		if dist > 15 {
			s.hierarchTeleportToMaster(h, master)
			return
		}

		// 距離 > 2 → 向主人移動
		if dist > 2 && h.MoveTimer <= 0 {
			s.companionMoveToward(h.ID, h.X, h.Y, h.MapID, h.ShowID, master.X, master.Y,
				func(id int32, x, y int32, heading int16) { ws.UpdateHierarchPosition(id, x, y, heading) })
			h.MoveTimer = 2
		}

		// 自動增益 + 自動治療（每 50 ticks = 10 秒，與 Java 一致）
		if h.BuffTimer <= 0 {
			s.hierarchAutoBuff(h, master)
			h.BuffTimer = 50
		}
	})

	// 移除過期/失效的祭司
	for _, id := range toRemove {
		h := ws.RemoveHierarch(id)
		if h == nil {
			continue
		}
		master := ws.GetByCharID(h.OwnerCharID)
		if master != nil {
			sendCompanionSoundEffect(master.Session, h.ID, 5936) // 解散音效
		}
		nearby := companionViewersAt(ws, h.X, h.Y, h.MapID, h.ShowID)
		for _, viewer := range nearby {
			sendCompanionRemove(viewer.Session, h.ID)
		}
	}
}

// hierarchTeleportToMaster 將祭司瞬移到主人身邊。
func (s *CompanionAISystem) hierarchTeleportToMaster(h *world.HierarchInfo, master *world.PlayerInfo) {
	ws := s.world

	// 對舊位置觀察者發送移除封包
	oldViewers := companionViewersAt(ws, h.X, h.Y, h.MapID, h.ShowID)
	for _, viewer := range oldViewers {
		sendCompanionRemove(viewer.Session, h.ID)
	}

	// 瞬移到主人附近
	newX := master.X + int32(world.RandInt(3)) - 1
	newY := master.Y + int32(world.RandInt(3)) - 1
	ws.TeleportHierarch(h.ID, newX, newY, master.MapID, master.Heading)

	// 對新位置觀察者發送出生封包
	newViewers := companionViewersAt(ws, h.X, h.Y, h.MapID, h.ShowID)
	for _, viewer := range newViewers {
		handler.SendHierarchPack(viewer.Session, h, master.Name)
	}
}

// hierarchAutoBuff 祭司自動增益邏輯。
// Java: L1HierarchInstance.noTarget() — 檢查主人 buff 狀態，缺少則施放。
// 消耗祭司自身 MP（每個技能 15 MP）。
func (s *CompanionAISystem) hierarchAutoBuff(h *world.HierarchInfo, master *world.PlayerInfo) {
	// 遍歷技能列表，檢查主人是否缺少 buff
	for _, skillID := range h.BuffSkills {
		if h.MP < 15 {
			break // MP 不足
		}

		// 檢查主人是否已有此 buff
		if master.ActiveBuffs != nil {
			if _, hasBuff := master.ActiveBuffs[skillID]; hasBuff {
				continue // 已有，跳過
			}
		}

		// 施放 buff（使用 GM buff 繞過消耗驗證）
		if s.deps.Skill != nil {
			if s.deps.Skill.ApplyGMBuff(master, skillID) {
				h.MP -= 15

				// 廣播祭司施法 GFX（6321 = 祭司治療音效）
				nearby := companionViewersAt(s.world, h.X, h.Y, h.MapID, h.ShowID)
				gfxData := handler.BuildSkillEffect(h.ID, 6321)
				handler.BroadcastToPlayers(nearby, gfxData)
			}
		}
	}

	// 自動治療：主人 HP < MaxHP * HealThreshold / 10 時治療
	if h.MP >= 15 && h.HealThreshold > 0 {
		threshold := master.MaxHP * int32(h.HealThreshold) / 10
		if master.HP < threshold {
			// 回復量 = 30 + 隨機 0-75（Java: lawful + random(75)）
			heal := int32(30 + world.RandInt(76))
			master.HP += heal
			if master.HP > master.MaxHP {
				master.HP = master.MaxHP
			}
			h.MP -= 15

			// 更新主人 HP + 治療特效
			handler.SendPlayerStatus(master.Session, master)
			nearby := companionViewersAt(s.world, master.X, master.Y, master.MapID, h.ShowID)
			gfxData := handler.BuildSkillEffect(master.CharID, 6321)
			handler.BroadcastToPlayers(nearby, gfxData)
		}
	}
}

