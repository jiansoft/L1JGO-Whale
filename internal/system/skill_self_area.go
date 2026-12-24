package system

import (
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

func isSelfAreaAttackSkill(skill *data.SkillInfo) bool {
	return skill.Type == 64 && skill.Area > 0 && (skill.DamageValue > 0 || skill.DamageDice > 0)
}

// executeSelfAreaAttackSkill 是以施法者為中心的範圍攻擊魔法。玩家與別人的寵物、召喚獸不會被波及，
// 只有攻城戰範圍內的敵對血盟例外（l1j-tw L1SkillUse.isTarget）。
func (s *SkillSystem) executeSelfAreaAttackSkill(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, nearby []*world.PlayerInfo) {
	targets := make([]handler.RangeSkillTarget, 0, 8)
	for _, target := range nearby {
		if target.Dead || isGMInvisible(target) || !s.warFoe(player, target, target.X, target.Y, target.MapID) ||
			s.inSafetyZone(player, target) {
			continue
		}
		if chebyshevDist(player.X, player.Y, target.X, target.Y) > int32(skill.Area) {
			continue
		}
		if !s.canSkillReachTarget(player, skill, target.MapID, target.X, target.Y) {
			continue
		}
		if s.tryCounterMagic(target, skill.SkillID) {
			continue
		}
		dmg := s.magicHitPlayer(sess, player, target, skill, nearby)
		targets = append(targets, handler.RangeSkillTarget{ObjectID: target.CharID, Hit: dmg > 0, Damage: dmg})
		s.freezePlayerWithSkill(player, target, skill)
	}

	for _, npc := range s.deps.World.GetNearbyNpcsInShow(player.X, player.Y, player.MapID, player.ShowID) {
		if npc.Dead || npcNeverHurt(npc) || npcBlocksSkillTargetLikeJava(npc, skill.SkillID) {
			continue
		}
		if chebyshevDist(player.X, player.Y, npc.X, npc.Y) > int32(skill.Area) {
			continue
		}
		if !s.canSkillReachTarget(player, skill, npc.MapID, npc.X, npc.Y) {
			continue
		}
		dmg := s.calcSelfAreaSkillNpcDamage(player, npc, skill)
		targets = append(targets, handler.RangeSkillTarget{ObjectID: npc.ID, Hit: dmg > 0, Damage: dmg})
		s.applySelfAreaSkillDamageToNpcNoVisual(sess, player, skill, npc, dmg, nearby)
	}

	for _, c := range s.companionsInBlast(player, skill, player.X, player.Y, 0) {
		if !s.warFoe(player, s.deps.World.GetByCharID(c.ownerID), c.x, c.y, c.mapID) {
			continue
		}
		dmg := s.hurtCompanionWithSkill(sess, player, skill, c, nearby)
		targets = append(targets, handler.RangeSkillTarget{ObjectID: c.id, Hit: dmg > 0, Damage: dmg})
	}

	if skill.CastGfx > 0 {
		data := handler.BuildRangeSkill(
			player.CharID,
			player.X,
			player.Y,
			player.Heading,
			skill.CastGfx,
			byte(skill.ActionID),
			handler.RangeSkillTypeNoDir,
			targets,
		)
		handler.BroadcastToPlayers(nearby, data)
	}
}

// magicHitPlayer 結算不另外播放命中畫面的魔法對玩家的傷害，回傳造成的傷害。
func (s *SkillSystem) magicHitPlayer(sess *net.Session, player, target *world.PlayerInfo, skill *data.SkillInfo, nearby []*world.PlayerInfo) int32 {
	res := s.deps.Scripting.CalcSkillDamage(s.buildPlayerSkillDamageContext(player, target, skill))
	dmg := s.reduceSkillDamage(player, target, skill, int32(res.Damage), nearby)
	s.clearShockStunEraseMagic(target) // 魔法消除挨了攻擊魔法就解除
	return s.hurtPlayerWithSkill(sess, player, target, dmg)
}

// calcSelfAreaSkillNpcDamage 是以施法者為中心的範圍攻擊魔法對怪物的傷害，與手上的武器無關。
func (s *SkillSystem) calcSelfAreaSkillNpcDamage(player *world.PlayerInfo, npc *world.NpcInfo, skill *data.SkillInfo) int32 {
	ctx := s.skillContextOnNpc(player, npc, skill)
	ctx.AttackerWeapon = 0
	return int32(s.deps.Scripting.CalcSkillDamage(ctx).Damage)
}

func (s *SkillSystem) applySelfAreaSkillDamageToNpcNoVisual(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, npc *world.NpcInfo, dmg int32, nearby []*world.PlayerInfo) {
	if dmg < 0 {
		dmg = 0
	}
	dmg = playerDamageToNpc(player, npc, dmg)
	if dmg > 0 && !(skill.DamageValue == 0 && skill.DamageDice == 0) {
		dmg = s.applyNpcKirtasMirrorMagicDamageLikeJava(player, npc, dmg, nearby)
	}
	// 副本武器需求檢查（火龍窟「必須裝備真死亡騎士烈炎之劍」）：自我中心 AoE 技能對副本怪同樣需符合武器需求。
	if dmg > 0 && npc.WeaponRequired != 0 {
		var equippedID int32
		if wpn := player.Equip.Weapon(); wpn != nil {
			equippedID = wpn.ItemID
		}
		if !npc.CanReceiveDamageFrom(equippedID) {
			dmg = 0
		}
	}
	if player.AttackView {
		handler.SendDamageNumbers(sess, npc.ID, dmg)
	}
	npc.RemoveDebuff(skillEraseMagic) // 魔法消除挨了攻擊魔法就解除，傷害已經算好了
	npc.HP -= dmg
	if npc.HP < 0 {
		npc.HP = 0
	}
	AddPlayerHateLikeJava(s.deps.World, npc, player, dmg)
	hpRatio := int16(0)
	if npc.MaxHP > 0 {
		hpRatio = int16((npc.HP * 100) / npc.MaxHP)
	}
	handler.BroadcastToPlayers(nearby, handler.BuildHpMeter(npc.ID, hpRatio))
	if npc.HP <= 0 {
		handleNpcDeath(npc, player, nearby, s.deps)
		return
	}

	if skill.SkillID == 80 && !npc.Paralyzed && !npc.HasDebuff(50) && !npc.HasDebuff(80) {
		if s.rollNpcStatus(player, npc, skill) {
			dur := skill.BuffDuration
			if dur <= 0 {
				dur = 16
			}
			npc.Paralyzed = true
			npc.AddDebuff(80, (dur+1)*5)
			handler.BroadcastToPlayers(nearby, handler.BuildPoison(npc.ID, 2))
		}
	}
}
