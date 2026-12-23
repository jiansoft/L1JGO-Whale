package system

import (
	"context"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// ========================================================================
//  Pet AI
// ========================================================================

func (s *CompanionAISystem) tickPets() {
	ws := s.world
	var toRemove []int32

	ws.AllPets(func(pet *world.PetInfo) {
		if pet.Dead {
			return
		}

		master := ws.GetByCharID(pet.OwnerCharID)
		if master == nil {
			// Master offline — save and remove
			toRemove = append(toRemove, pet.ID)
			return
		}

		// Decrement cooldowns
		if pet.AttackTimer > 0 {
			pet.AttackTimer--
		}
		if pet.MoveTimer > 0 {
			pet.MoveTimer--
		}

		// 主人換地圖或進出副本（ShowID）時，寵物瞬移過去並放棄原本的目標。
		if pet.MapID != master.MapID || pet.ShowID != master.ShowID {
			s.petTeleportToMaster(pet, master)
			return
		}

		dist := chebyshev32(pet.X, pet.Y, master.X, master.Y)

		// Java: auto-teleport if > 5 tiles from master (for non-rest/extend/alert)
		if dist > 5 && pet.Status != world.PetStatusRest &&
			pet.Status != world.PetStatusExtend && pet.Status != world.PetStatusAlert {
			s.petTeleportToMaster(pet, master)
			return
		}

		switch pet.Status {
		case world.PetStatusRest:
			// Stay in place, clear aggro
			pet.AggroTarget = 0
			pet.AggroPlayerID = 0

		case world.PetStatusAggressive:
			// 寵物比賽：攻擊目標寵物
			if pet.AggroPetID != 0 {
				if pet.AttackTimer <= 0 {
					s.petAttackPetTarget(pet)
				}
				// 向目標寵物移動（非跟隨主人）
				if target := ws.GetPet(pet.AggroPetID); target != nil && !target.Dead {
					td := chebyshev32(pet.X, pet.Y, target.X, target.Y)
					if td > 1 && pet.MoveTimer <= 0 {
						s.companionMoveToward(pet.ID, pet.X, pet.Y, pet.MapID, pet.ShowID, target.X, target.Y,
							func(id int32, x, y int32, h int16) { ws.UpdatePetPosition(id, x, y, h) })
						pet.MoveTimer = 2
					}
				}
				break
			}
			// Attack nearest NPC if no target
			if pet.AggroTarget == 0 {
				s.petScanForTarget(pet)
			}
			if pet.AggroTarget != 0 && pet.AttackTimer <= 0 {
				s.petAttackTarget(pet)
			}
			if dist > 2 && pet.MoveTimer <= 0 {
				s.companionMoveToward(pet.ID, pet.X, pet.Y, pet.MapID, pet.ShowID, master.X, master.Y,
					func(id int32, x, y int32, h int16) { ws.UpdatePetPosition(id, x, y, h) })
				pet.MoveTimer = 2
			}

		case world.PetStatusDefensive:
			// Only counterattack (aggro set by being attacked)
			if pet.AggroTarget != 0 && pet.AttackTimer <= 0 {
				s.petAttackTarget(pet)
			}
			if dist > 2 && pet.MoveTimer <= 0 {
				s.companionMoveToward(pet.ID, pet.X, pet.Y, pet.MapID, pet.ShowID, master.X, master.Y,
					func(id int32, x, y int32, h int16) { ws.UpdatePetPosition(id, x, y, h) })
				pet.MoveTimer = 2
			}

		case world.PetStatusExtend:
			// Move away from master if too close
			if dist < 5 && pet.MoveTimer <= 0 {
				awayX := pet.X + (pet.X - master.X)
				awayY := pet.Y + (pet.Y - master.Y)
				s.companionMoveToward(pet.ID, pet.X, pet.Y, pet.MapID, pet.ShowID, awayX, awayY,
					func(id int32, x, y int32, h int16) { ws.UpdatePetPosition(id, x, y, h) })
				pet.MoveTimer = 3
			}

		case world.PetStatusAlert:
			// Guard position: attack nearby, return to home if drifted
			homeDist := chebyshev32(pet.X, pet.Y, pet.HomeX, pet.HomeY)
			if homeDist > 1 && pet.AggroTarget == 0 && pet.MoveTimer <= 0 {
				s.companionMoveToward(pet.ID, pet.X, pet.Y, pet.MapID, pet.ShowID, pet.HomeX, pet.HomeY,
					func(id int32, x, y int32, h int16) { ws.UpdatePetPosition(id, x, y, h) })
				pet.MoveTimer = 2
			}
			if pet.AggroTarget == 0 {
				s.petScanForTarget(pet)
			}
			if pet.AggroTarget != 0 && pet.AttackTimer <= 0 {
				s.petAttackTarget(pet)
			}

		case world.PetStatusWhistle:
			// Move toward master, switch to rest when close
			if dist <= 2 {
				pet.Status = world.PetStatusRest
				pet.AggroTarget = 0
			} else if pet.MoveTimer <= 0 {
				s.companionMoveToward(pet.ID, pet.X, pet.Y, pet.MapID, pet.ShowID, master.X, master.Y,
					func(id int32, x, y int32, h int16) { ws.UpdatePetPosition(id, x, y, h) })
				pet.MoveTimer = 1
			}
		}
	})

	// Remove orphaned pets (master offline) — save to DB
	for _, id := range toRemove {
		pet := ws.RemovePet(id)
		if pet == nil {
			continue
		}
		// Save to DB before removing
		s.savePetToDB(pet)
		nearby := companionViewersAt(ws, pet.X, pet.Y, pet.MapID, pet.ShowID)
		for _, viewer := range nearby {
			sendCompanionRemove(viewer.Session, pet.ID)
		}
	}
}

// petScanForTarget finds the closest alive monster within range 8 for a pet.
// 只攻擊怪物（L1Monster），不攻擊商店、守衛等友好 NPC。
// 安全區內不主動攻擊。
func (s *CompanionAISystem) petScanForTarget(pet *world.PetInfo) {
	// 安全區內不主動攻擊
	if s.deps.MapData != nil && s.deps.MapData.IsSafetyZone(pet.MapID, pet.X, pet.Y) {
		return
	}
	nearby := s.world.GetNearbyNpcs(pet.X, pet.Y, pet.MapID)
	var bestDist int32 = 999
	for _, npc := range nearby {
		if npc.Dead || npc.Impl != "L1Monster" {
			continue
		}
		d := chebyshev32(pet.X, pet.Y, npc.X, npc.Y)
		if d <= 8 && d < bestDist {
			bestDist = d
			pet.AggroTarget = npc.ID
		}
	}
}

// petAttackTarget makes the pet attack its current target NPC.
func (s *CompanionAISystem) petAttackTarget(pet *world.PetInfo) {
	ws := s.world
	targetNpc := ws.GetNpc(pet.AggroTarget)
	if targetNpc == nil || targetNpc.Dead {
		pet.AggroTarget = 0
		return
	}

	dist := chebyshev32(pet.X, pet.Y, targetNpc.X, targetNpc.Y)
	if dist > int32(pet.Ranged) || (dist > 1 && pet.Ranged <= 1) {
		// Move toward target
		if pet.MoveTimer <= 0 {
			s.companionMoveToward(pet.ID, pet.X, pet.Y, pet.MapID, pet.ShowID, targetNpc.X, targetNpc.Y,
				func(id int32, x, y int32, h int16) { ws.UpdatePetPosition(id, x, y, h) })
			pet.MoveTimer = 2
		}
		return
	}

	// Calculate damage (simplified)
	dmg := pet.AtkDmg + int32(pet.DamageByWeapon)
	if dmg <= 0 {
		dmg = int32(pet.Level)/2 + 1
	}
	variance := int32(world.RandInt(int(dmg/4+1))) - dmg/8
	dmg += variance
	if dmg < 1 {
		dmg = 1
	}
	dmg = reduceNpcPhysicalDamage(targetNpc, dmg)
	if npcImmuneToPlayer(ws.GetByCharID(pet.OwnerCharID), targetNpc) {
		dmg = 0
	}

	if dmg > 0 {
		targetNpc.HP -= dmg
	}
	heading := calcNpcHeading(pet.X, pet.Y, targetNpc.X, targetNpc.Y)

	// 廣播攻擊動畫
	nearby := companionViewersAt(ws, pet.X, pet.Y, pet.MapID, pet.ShowID)
	petAtkData := buildNpcAttack(pet.ID, targetNpc.ID, dmg, heading)
	handler.BroadcastToPlayers(nearby, petAtkData)

	// 傷害歸屬主人（仇恨累加到主人 SessionID）
	master := ws.GetByCharID(pet.OwnerCharID)
	if master != nil && dmg > 0 {
		addCompanionHate(targetNpc, master, pet.ID, dmg)
	}

	// NPC 反擊 — 簡化傷害計算
	if dmg > 0 && targetNpc.HP > 0 {
		retalDmg := int32(targetNpc.Level) / 2
		if retalDmg < 1 {
			retalDmg = 1
		}
		retalDmg += int32(world.RandInt(int(retalDmg/2 + 1)))
		// 寵物 AC 減傷
		acReduction := int32(-pet.AC) / 3
		retalDmg -= acReduction
		if retalDmg < 1 {
			retalDmg = 1
		}
		pet.HP -= retalDmg
		if pet.HP <= 0 {
			if s.deps.PetLife != nil {
				s.deps.PetLife.PetDie(pet)
			}
			if master != nil {
				sendCompanionHpMeter(master.Session, pet.ID, 0, pet.MaxHP)
			}
			return
		}
	}

	// 更新主人的寵物血量
	if master != nil {
		sendCompanionHpMeter(master.Session, pet.ID, pet.HP, pet.MaxHP)
	}

	// 攻擊冷卻
	atkCooldown := 10
	if pet.AtkSpeed > 0 {
		atkCooldown = int(pet.AtkSpeed) / 200
		if atkCooldown < 3 {
			atkCooldown = 3
		}
	}
	pet.AttackTimer = atkCooldown

	// NPC 死亡 → 統一走 handleNpcDeath（含經驗分配、掉落、善惡）+ 寵物自身經驗
	if targetNpc.HP <= 0 {
		targetNpc.HP = 0
		pet.AggroTarget = 0

		if master != nil {
			handleNpcDeath(targetNpc, master, nearby, s.deps)
		} else if !transformNpc(targetNpc, nearby, s.deps) {
			// 主人離線：僅做基礎死亡處理
			targetNpc.Dead = true
			ws.NpcDied(targetNpc)
			targetNpc.DeleteTimer = 50
			if targetNpc.RespawnDelay > 0 {
				targetNpc.RespawnTimer = targetNpc.RespawnDelay * 5
			}
			ClearHateList(targetNpc)
			for _, viewer := range nearby {
				handler.SendActionGfx(viewer.Session, targetNpc.ID, 8)
				handler.SendNpcDeadPack(viewer.Session, targetNpc)
			}
		}

		// 寵物經驗由 handleNpcDeath 依寵物自己的仇恨份額發放（Java CalcExp.AddExpPet）
	}
}

// petAttackPetTarget 寵物比賽：攻擊目標寵物（pet-vs-pet）。
func (s *CompanionAISystem) petAttackPetTarget(pet *world.PetInfo) {
	ws := s.world
	target := ws.GetPet(pet.AggroPetID)
	if target == nil || target.Dead {
		pet.AggroPetID = 0
		return
	}

	dist := chebyshev32(pet.X, pet.Y, target.X, target.Y)
	if dist > int32(pet.Ranged) || (dist > 1 && pet.Ranged <= 1) {
		return // 距離不夠，等移動
	}

	// 傷害計算（與 petAttackTarget 一致）
	dmg := pet.AtkDmg + int32(pet.DamageByWeapon)
	if dmg <= 0 {
		dmg = int32(pet.Level)/2 + 1
	}
	variance := int32(world.RandInt(int(dmg/4+1))) - dmg/8
	dmg += variance

	// 目標 AC 減傷
	acReduction := int32(-target.AC) / 3
	dmg -= acReduction
	if dmg < 1 {
		dmg = 1
	}

	// 扣血
	target.HP -= dmg
	heading := calcNpcHeading(pet.X, pet.Y, target.X, target.Y)

	// 廣播攻擊動畫
	nearby := companionViewersAt(ws, pet.X, pet.Y, pet.MapID, pet.ShowID)
	petAtkData := buildNpcAttack(pet.ID, target.ID, dmg, heading)
	handler.BroadcastToPlayers(nearby, petAtkData)

	// 目標寵物死亡
	if target.HP <= 0 {
		if s.deps.PetLife != nil {
			s.deps.PetLife.PetDie(target)
		}
		targetMaster := ws.GetByCharID(target.OwnerCharID)
		if targetMaster != nil {
			sendCompanionHpMeter(targetMaster.Session, target.ID, 0, target.MaxHP)
		}
	} else {
		// 更新目標寵物主人的 HP 條
		targetMaster := ws.GetByCharID(target.OwnerCharID)
		if targetMaster != nil {
			sendCompanionHpMeter(targetMaster.Session, target.ID, target.HP, target.MaxHP)
		}
	}

	// 更新自己主人的 HP 條
	master := ws.GetByCharID(pet.OwnerCharID)
	if master != nil {
		sendCompanionHpMeter(master.Session, pet.ID, pet.HP, pet.MaxHP)
	}

	// 攻擊冷卻
	atkCooldown := 10
	if pet.AtkSpeed > 0 {
		atkCooldown = int(pet.AtkSpeed) / 200
		if atkCooldown < 3 {
			atkCooldown = 3
		}
	}
	pet.AttackTimer = atkCooldown
}

// savePetToDB saves pet state to database (fire-and-forget with short timeout).
func (s *CompanionAISystem) savePetToDB(pet *world.PetInfo) {
	if s.deps.PetRepo == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s.deps.PetRepo.Save(ctx, &persist.PetRow{
		ItemObjID: pet.ItemObjID,
		ObjID:     pet.ID,
		NpcID:     pet.NpcID,
		Name:      pet.Name,
		Level:     pet.Level,
		HP:        pet.HP,
		MaxHP:     pet.MaxHP,
		MP:        pet.MP,
		MaxMP:     pet.MaxMP,
		Exp:       pet.Exp,
		Lawful:    pet.Lawful,
	})
}
