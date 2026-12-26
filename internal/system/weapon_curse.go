package system

import (
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// ---------- 骰子匕首、深紅之弩、大法師魔杖 ----------
//
// 這三把打中時不是多一點魔法傷害，而是別的效果，對怪物與玩家都有用（l1j-tw L1Attack.calcPcDamage、calcNpcDamage）。

const (
	weaponDiceDagger        int32 = 2
	weaponDiceDaggerCursed  int32 = 200002
	weaponCrimsonBow        int32 = 204
	weaponCrimsonBowBlessed int32 = 100204
	weaponArchmageStaff     int32 = 261

	skillDisease      int32 = 56
	statusFetter      int32 = 4000 // 束縛（Java: STATUS_FREEZE）
	skillCounterMagic int32 = 31

	diceDaggerChance = 2 // %
	fetterChance     = 2 // %
	fetterSeconds    = 8
	fetterGfx        = 4184
	msgItemVanished  = 158 // \f1%0%s 消失。
)

// weaponCurseOnNpc 是這三把武器打中怪物、寵物或召喚獸時的效果；ok 是 false 代表不是這三把。
func weaponCurseOnNpc(player *world.PlayerInfo, npc *world.NpcInfo, weaponItemID int32, nearby []*world.PlayerInfo, deps *handler.Deps) (damage int32, ok bool) {
	switch weaponItemID {
	case weaponDiceDagger, weaponDiceDaggerCursed:
		return diceDaggerDamage(deps, player, npc.HP, npc.Name), true
	case weaponCrimsonBow, weaponCrimsonBowBlessed:
		if world.RandInt(100) < fetterChance && !npcCubeIgnitionImmune(npc) {
			npc.Paralyzed = true
			npc.AddDebuff(statusFetter, fetterSeconds*statusTicksPerSec)
			handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(npc.ID, fetterGfx))
		}
		return 0, true
	case weaponArchmageStaff:
		skill := deps.Skills.Get(skillDisease)
		if skill != nil && world.RandInt(1000) < diseaseChance(npc.CurrentMR()) && npcStatusLands(deps.World, player, npc, skill) {
			npc.AddDebuff(skillDisease, skill.BuffDuration*statusTicksPerSec)
			handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(npc.ID, skill.CastGfx))
		}
		return 0, true
	}
	return 0, false
}

// weaponCurseOnPlayer 是這三把武器打中玩家時的效果，回傳多出來的傷害。
func weaponCurseOnPlayer(deps *handler.Deps, attacker, target *world.PlayerInfo, nearby []*world.PlayerInfo) int32 {
	wpn := attacker.Equip.Weapon()
	if wpn == nil {
		return 0
	}
	switch wpn.ItemID {
	case weaponDiceDagger, weaponDiceDaggerCursed:
		return diceDaggerDamage(deps, attacker, target.HP, target.Name)
	case weaponCrimsonBow, weaponCrimsonBowBlessed:
		if world.RandInt(100) < fetterChance {
			fetterPlayer(deps, target, nearby)
		}
	case weaponArchmageStaff:
		skill := deps.Skills.Get(skillDisease)
		if skill == nil || world.RandInt(1000) >= diseaseChance(int(handler.TotalMR(target))) || shrugsOff(target, skillDisease) ||
			statusRoll(100) >= playerStatusChance(attacker, target, skill) {
			return 0
		}
		deps.Skill.ApplyNpcDebuff(target, skill)
		handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, skill.CastGfx))
	}
	return 0
}

// diceDaggerDamage 有 2% 機率扣掉對方現有血量的三分之二，然後匕首消失。
func diceDaggerDamage(deps *handler.Deps, player *world.PlayerInfo, targetHP int32, targetName string) int32 {
	wpn := player.Equip.Weapon()
	if wpn == nil || world.RandInt(100) >= diceDaggerChance {
		return 0
	}
	handler.SendServerMessageArgs(player.Session, msgItemVanished, wpn.Name)
	destroyItem(deps, player, wpn, reasonWeaponEffect, targetName)
	return targetHP * 2 / 3
}

// diseaseChance 是大法師魔杖讓對方染上疾病的機率（千分之幾）：魔防 10 以下 5%，不到 20 是 1%，再高就無效。
func diseaseChance(mr int) int {
	switch {
	case mr < 10:
		return 50
	case mr < 20:
		return 10
	}
	return 0
}

// fetterPlayer 把玩家綁在原地幾秒；凍結中、開著絕對屏障的無效，魔法屏障可以抵銷一次（Java: L1WeaponSkill.isFreeze）。
func fetterPlayer(deps *handler.Deps, target *world.PlayerInfo, nearby []*world.PlayerInfo) {
	if target.Paralyzed || playerCubeIgnitionImmune(target) {
		return
	}
	if spendCounterMagic(deps, target, nearby) {
		return
	}
	target.AddBuff(&world.ActiveBuff{SkillID: statusFetter, TicksLeft: fetterSeconds * statusTicksPerSec, SetParalyzed: true})
	target.Paralyzed = true
	handler.SendParalysis(target.Session, handler.BindApply)
	handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, fetterGfx))
}

// spendCounterMagic 用掉玩家身上的魔法屏障來抵銷一次武器的效果，沒有屏障時回傳 false。
func spendCounterMagic(deps *handler.Deps, target *world.PlayerInfo, nearby []*world.PlayerInfo) bool {
	if !target.HasBuff(skillCounterMagic) {
		return false
	}
	deps.Skill.RemoveBuffAndRevert(target, skillCounterMagic)
	if shield := deps.Skills.Get(skillCounterMagic); shield != nil {
		handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(target.CharID, shield.CastGfx))
	}
	return true
}

// destroyItem 毀掉一件裝備，正穿著的先脫下來。
func destroyItem(deps *handler.Deps, player *world.PlayerInfo, item *world.InvItem, reason, detail string) {
	if item.Equipped && deps.Equip != nil {
		if slot := deps.Equip.FindEquippedSlot(player, item); slot != world.SlotNone {
			deps.Equip.UnequipSlot(player.Session, player, slot)
		}
	}
	if player.Equip.Weapon() == item {
		player.Equip.Set(world.SlotWeapon, nil)
	}
	player.Inv.RemoveItem(item.ObjectID, item.Count)
	deps.ItemFlow.Record(player, reason, detail)
	handler.SendRemoveInventoryItem(player.Session, item.ObjectID)
	handler.SendWeightUpdate(player.Session, player)
}
