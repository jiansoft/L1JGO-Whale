package system

import (
	"math"

	"github.com/l1jgo/server/internal/combat"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// --- 屬性常數（Java: L1Skills.ATTR_*）---
const (
	attrNone  = 0
	attrEarth = 1
	attrFire  = 2
	attrWater = 4
	attrWind  = 8
)

const skillBerserkers int32 = 55 // 狂暴術

// weaponSpell 是武器打中時發動的一次魔法。
type weaponSpell struct {
	damage     float64
	attr       int
	area       int  // 波及的範圍，0 只有打中的目標，-1 是整個畫面
	aroundSelf bool // 範圍以攻擊者為中心，否則是打中的目標
	gfx        int32
	gfxOnSelf  bool
	arrow      bool  // 特效從攻擊者飛向目標
	status     int32 // 附帶的狀態
	seconds    int
}

// rollWeaponSpell 擲骰決定武器這一下有沒有發動魔法（Java: L1WeaponSkill）。
func rollWeaponSpell(player *world.PlayerInfo, weaponItemID int32, table *data.WeaponSkillTable) (weaponSpell, bool) {
	switch weaponItemID {
	case 124: // 巴風特魔杖
		return intellectSpell(player, 14, 1.8, weaponSpell{attr: attrEarth, gfx: 129})
	case 264: // 雷雨之劍
		return intellectSpell(player, 4, 2, weaponSpell{attr: attrWind, gfx: 10})
	case 263: // 酷寒之矛
		return intellectSpell(player, 5, 1.4, weaponSpell{attr: attrWater, area: 3, gfx: 1804})
	case 260: // 狂風之劍
		return intellectSpell(player, 4, 1.5, weaponSpell{attr: attrWind, area: 4, aroundSelf: true, gfx: 758, gfxOnSelf: true})
	}
	info := table.Get(weaponItemID)
	if info == nil || world.RandInt(100) >= info.Probability {
		return weaponSpell{}, false
	}
	spell := weaponSpell{
		damage: float64(info.FixDamage), attr: info.Attr, area: info.Area,
		gfx: info.EffectID, gfxOnSelf: info.EffectTarget == 1, arrow: info.ArrowType,
	}
	if info.RandomDamage > 0 {
		spell.damage += float64(world.RandInt(info.RandomDamage))
	}
	if info.SkillTime > 0 {
		spell.status, spell.seconds = info.SkillID, info.SkillTime
	}
	return spell, true
}

// intellectSpell 是傷害看智力與魔攻的武器魔法，有 chance% 的機率發動；狂暴術再增加兩成。
func intellectSpell(player *world.PlayerInfo, chance int, rate float64, spell weaponSpell) (weaponSpell, bool) {
	power := int(player.Intel) + calcPlayerSPLikeJava(player)
	if world.RandInt(100) >= chance || power <= 0 {
		return weaponSpell{}, false
	}
	base := rate
	if player.HasBuff(skillBerserkers) {
		base += 0.2
	}
	spell.damage = float64(power)*base + float64(world.RandInt(power))*rate
	return spell, true
}

// processWeaponSkillProc 在玩家打中怪物、寵物或召喚獸後發動武器的特效，回傳多出來的傷害。
func processWeaponSkillProc(player *world.PlayerInfo, npc *world.NpcInfo, weaponItemID int32, nearby []*world.PlayerInfo, deps *handler.Deps) int32 {
	if damage, ok := weaponCurseOnNpc(player, npc, weaponItemID, nearby, deps); ok {
		return damage
	}
	spell, ok := rollWeaponSpell(player, weaponItemID, deps.WeaponSkills)
	if !ok || isNpcFrozen(npc) {
		return 0
	}
	if spell.status != 0 {
		npc.AddDebuff(spell.status, spell.seconds*statusTicksPerSec)
	}
	spell.show(player, npc.ID, npc.X, npc.Y, nearby)
	if spell.area != 0 {
		// 打的是怪物時只波及怪物，打寵物、召喚獸時和打玩家一樣
		spell.splash(deps, player, npc.ID, npc.X, npc.Y, findCompanion(deps.World, npc.ID) != nil, nearby)
	}
	return int32(max(0, calcWeaponSkillDmgReduction(player, npc, spell.damage, spell.attr)))
}

// weaponProcOnPlayer 在玩家打中玩家後發動武器的特效，回傳多出來的傷害。
func weaponProcOnPlayer(deps *handler.Deps, attacker, target *world.PlayerInfo, nearby []*world.PlayerInfo) int32 {
	wpn := attacker.Equip.Weapon()
	if wpn == nil {
		return 0
	}
	curse := weaponCurseOnPlayer(deps, attacker, target, nearby)
	spell, ok := rollWeaponSpell(attacker, wpn.ItemID, deps.WeaponSkills)
	if !ok {
		return curse
	}
	spell.show(attacker, target.CharID, target.X, target.Y, nearby)
	if spell.area != 0 {
		spell.splash(deps, attacker, target.CharID, target.X, target.Y, true, nearby)
	}
	damage, landed := spell.onPlayer(deps, attacker, target, nearby)
	if landed && spell.status != 0 {
		if skill := deps.Skills.Get(spell.status); skill != nil {
			status := *skill
			status.BuffDuration = spell.seconds
			deps.Skill.ApplyNpcDebuff(target, &status)
		}
	}
	return damage
}

// show 播放武器特效。
func (s weaponSpell) show(player *world.PlayerInfo, targetID, x, y int32, nearby []*world.PlayerInfo) {
	switch {
	case s.gfx == 0:
	case s.arrow:
		for _, viewer := range nearby {
			handler.SendUseAttackSkill(viewer.Session, player.CharID, targetID, 0, player.Heading, s.gfx, 6, player.X, player.Y, x, y)
		}
	default:
		if s.gfxOnSelf {
			targetID = player.CharID
		}
		handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(targetID, s.gfx))
	}
}

// onPlayer 是魔法對玩家的傷害；凍結中、開著絕對屏障的無效，魔法屏障抵銷一次。
func (s weaponSpell) onPlayer(deps *handler.Deps, caster, target *world.PlayerInfo, nearby []*world.PlayerInfo) (damage int32, landed bool) {
	if playerCubeIgnitionImmune(target) || spendCounterMagic(deps, target, nearby) {
		return 0, false
	}
	var resist int16
	switch s.attr {
	case attrEarth:
		resist = target.EarthRes
	case attrFire:
		resist = target.FireRes
	case attrWater:
		resist = target.WaterRes
	case attrWind:
		resist = target.WindRes
	}
	return int32(max(0, weaponMagicReduction(caster, int(handler.TotalMR(target)), int(resist), s.damage))), true
}

// splash 讓打中的目標（mainID）附近也受到傷害；hitsPlayers 時連其他玩家、寵物與召喚獸都會波及。
func (s weaponSpell) splash(deps *handler.Deps, player *world.PlayerInfo, mainID, x, y int32, hitsPlayers bool, nearby []*world.PlayerInfo) {
	if s.aroundSelf {
		x, y = player.X, player.Y
	}
	s.splashNpcs(deps, player, mainID, x, y, nearby)
	if hitsPlayers {
		s.splashPlayers(deps, player, mainID, x, y, nearby)
	}
}

// splashPlayers 波及附近的玩家和別人的寵物、召喚獸；在安全區裡的不會受傷。
func (s weaponSpell) splashPlayers(deps *handler.Deps, player *world.PlayerInfo, mainID, x, y int32, nearby []*world.PlayerInfo) {
	exposed := func(tx, ty int32) bool {
		return (s.area < 0 || chebyshevDist(x, y, tx, ty) <= int32(s.area)) &&
			!eitherInSafetyZone(deps, player.MapID, player.X, player.Y, tx, ty)
	}
	for _, p := range deps.World.GetNearbyPlayersInShow(x, y, player.MapID, player.SessionID, player.ShowID) {
		if p.CharID == mainID || p.Dead || isGMInvisible(p) || !exposed(p.X, p.Y) {
			continue
		}
		if damage, _ := s.onPlayer(deps, player, p, nearby); damage > 0 {
			handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(p.CharID, 2))
			woundPlayer(deps, player, p, damage)
		}
	}
	for _, c := range nearbyCompanions(deps.World, x, y, player.MapID, player.ShowID) {
		if c.id == mainID || c.ownerID == player.CharID || !exposed(c.x, c.y) {
			continue
		}
		damage := int32(calcWeaponSkillDmgReduction(player, c.fullBody(deps.Npcs), s.damage, s.attr))
		if damage = playerDamageToCompanion(deps, c, damage); damage > 0 {
			handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(c.id, 2))
			woundCompanion(deps, c, player.CharID, damage)
		}
	}
}

// splashNpcs 波及附近的怪物。
func (s weaponSpell) splashNpcs(deps *handler.Deps, player *world.PlayerInfo, mainID, centerX, centerY int32, nearby []*world.PlayerInfo) {
	ws, mapID := deps.World, player.MapID
	npcs := ws.GetNearbyNpcsInShow(centerX, centerY, mapID, player.ShowID)

	for _, target := range npcs {
		// 排除主目標（由主攻擊處理）和已死亡的
		if target.ID == mainID || target.Dead || npcNeverHurt(target) {
			continue
		}
		// 距離檢查
		dist := chebyshevDist(centerX, centerY, target.X, target.Y)
		if s.area > 0 && dist > int32(s.area) {
			continue
		}

		// 凍結免疫
		if isNpcFrozen(target) {
			continue
		}

		// 獨立計算每個目標的 MR + 屬性減傷
		dmg := calcWeaponSkillDmgReduction(player, target, s.damage, s.attr)
		if dmg <= 0 {
			continue
		}

		// 副本武器需求檢查（火龍窟「必須裝備真死亡騎士烈炎之劍」）：
		// 武器技能 AoE 命中副本怪時若主武器不符 → 該目標傷害歸 0、跳過後續扣血與廣播。
		if target.WeaponRequired != 0 {
			var equippedID int32
			if wpn := player.Equip.Weapon(); wpn != nil {
				equippedID = wpn.ItemID
			}
			if !target.CanReceiveDamageFrom(equippedID) {
				continue
			}
		}

		// 扣血
		target.HP -= int32(dmg)
		if target.HP < 0 {
			target.HP = 0
		}

		// 武器技能傷害累加仇恨
		AddPlayerHateLikeJava(ws, target, player, int32(dmg))

		// 廣播受傷動畫
		for _, viewer := range nearby {
			handler.SendActionGfx(viewer.Session, target.ID, 2) // ACTION_Damage = 2
		}

		// 血量更新
		hpRatio := int16(0)
		if target.MaxHP > 0 {
			hpRatio = int16((target.HP * 100) / target.MaxHP)
		}
		for _, viewer := range nearby {
			handler.SendHpMeter(viewer.Session, target.ID, hpRatio)
		}

		// 死亡檢查
		if target.HP <= 0 {
			deps.Combat.HandleNpcDeath(target, player, nearby)
		}
	}
}

// calcWeaponSkillDmgReduction 計算武器技能的 MR 減傷 + 屬性抗性減傷。
// Java: L1WeaponSkill.calcDamageReduction()
func calcWeaponSkillDmgReduction(caster *world.PlayerInfo, target *world.NpcInfo, dmg float64, attr int) float64 {
	if dmg <= 0 {
		return 0
	}

	// 凍結/絕對屏障 → 傷害為 0
	if isNpcFrozen(target) {
		return 0
	}

	var resist int
	switch attr {
	case attrEarth:
		resist = int(target.EarthRes)
	case attrFire:
		resist = int(target.FireRes)
	case attrWater:
		resist = int(target.WaterRes)
	case attrWind:
		resist = int(target.WindRes)
	}
	return weaponMagicReduction(caster, target.CurrentMR(), resist, dmg)
}

// weaponMagicReduction 依目標的魔防與屬性抗性計算武器魔法減傷（Java: L1WeaponSkill.calcDamageReduction）。
func weaponMagicReduction(caster *world.PlayerInfo, mr, resist int, dmg float64) float64 {
	magicHit := caster.InitBonus.MagicHit
	var mrFloor float64
	if mr <= 100 {
		mrFloor = math.Floor(float64(mr-magicHit) / 2)
	} else {
		mrFloor = math.Floor(float64(mr-magicHit) / 10)
	}
	var mrCoeff float64
	if mr <= 100 {
		mrCoeff = 1.0 - 0.01*mrFloor
	} else {
		mrCoeff = 0.6 - 0.01*mrFloor
	}
	if mrCoeff < 0 {
		mrCoeff = 0
	}
	dmg *= mrCoeff

	return dmg * (1 - combat.ResistRate(resist))
}

// isNpcFrozen 檢查 NPC 是否處於凍結/絕對屏障狀態（武器技能無效）。
// Java: L1WeaponSkill.isFreeze()
func isNpcFrozen(npc *world.NpcInfo) bool {
	// 凍結（ICE_LANCE=50, FREEZING_BLIZZARD=80, EARTH_BIND=157）
	if npc.HasDebuff(50) || npc.HasDebuff(80) || npc.HasDebuff(157) {
		return true
	}
	// 絕對屏障（ABSOLUTE_BARRIER=78）— NPC 不常用但保留檢查
	if npc.HasDebuff(78) {
		return true
	}
	return false
}
