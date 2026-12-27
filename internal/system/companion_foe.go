package system

import (
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

const (
	companionPvPDivisor  = 8  // 寵物、召喚獸與玩家互打時傷害只剩八分之一
	lowLevelStrikeBonus  = 10 // 未滿 10 級的寵物、召喚獸打玩家時多 10 點
	lowLevelStrikeBelow  = 10
	rangedCompanionReach = 10 // 射程到這個距離以上算遠程攻擊，玩家可以用迴避率躲開
)

// foe 是寵物或召喚獸正在打的對象：怪物、玩家，或別人的寵物與召喚獸，npc、player、other 只有一個不是 nil。
type foe struct {
	npc    *world.NpcInfo
	player *world.PlayerInfo
	other  *companion

	id, x, y                 int32
	mapID                    int16
	showID                   int32
	level, ac, mr            int
	fire, water, wind, earth int
	reduction                int32
}

func npcFoe(npc *world.NpcInfo) foe {
	return foe{
		npc: npc, id: npc.ID, x: npc.X, y: npc.Y, mapID: npc.MapID, showID: npc.ShowID,
		level: int(npc.Level), ac: npc.CurrentAC(), mr: npc.CurrentMR(), reduction: npc.DamageReduction,
		fire: int(npc.FireRes), water: int(npc.WaterRes), wind: int(npc.WindRes), earth: int(npc.EarthRes),
	}
}

func playerFoe(p *world.PlayerInfo) foe {
	return foe{
		player: p, id: p.CharID, x: p.X, y: p.Y, mapID: p.MapID, showID: p.ShowID,
		level: int(p.Level), ac: p.ArmorClass(), mr: int(handler.TotalMR(p)),
		fire: int(p.FireRes), water: int(p.WaterRes), wind: int(p.WindRes), earth: int(p.EarthRes),
	}
}

func companionFoe(c *companion) foe {
	return foe{
		other: c, id: c.id, x: c.x, y: c.y, mapID: c.mapID, showID: c.showID,
		level: int(c.level), ac: c.ac, mr: c.mr, reduction: c.reduction,
	}
}

// findFoe 找出寵物或召喚獸的目標；死亡、離開、隱身、進了安全區，或中了黑闇之影而追不到時回傳 false。
func (s *CompanionAISystem) findFoe(c *companion) (foe, bool) {
	ws := s.world
	var f foe
	if npc := ws.GetNpc(*c.target); npc != nil {
		f = npcFoe(npc)
		return f, companionCanAttack(npc) && !darknessHides(c.body, f.x, f.y)
	}
	if p := ws.GetByCharID(*c.target); p != nil && !p.Dead && !p.Invisible && p.CharID != c.ownerID {
		f = playerFoe(p)
	} else if other := findCompanion(ws, *c.target); other != nil && other.ownerID != c.ownerID {
		f = companionFoe(other)
	} else {
		return foe{}, false
	}
	return f, f.mapID == c.mapID && f.showID == c.showID && !darknessHides(c.body, f.x, f.y) &&
		!eitherInSafetyZone(s.deps, c.mapID, c.x, c.y, f.x, f.y)
}

// eitherInSafetyZone 回報兩個位置是否有一個在安全區。寵物、召喚獸與玩家互打時只要有一方在安全區就不會受傷。
func eitherInSafetyZone(deps *handler.Deps, mapID int16, x1, y1, x2, y2 int32) bool {
	return deps.MapData != nil && (deps.MapData.IsSafetyZone(mapID, x1, y1) || deps.MapData.IsSafetyZone(mapID, x2, y2))
}

// companionPvPDamage 是寵物、召喚獸與玩家互打的最後傷害：平常只有八分之一，受傷的一方在攻城戰範圍內則不減
// （l1j-tw L1Attack.calcPcNpcDamage、calcNpcPcDamage 與 L1Magic）。
func companionPvPDamage(deps *handler.Deps, damage, x, y int32, mapID int16) int32 {
	if castleWarAtPoint(x, y, mapID, deps) != 0 {
		return damage
	}
	return damage / companionPvPDivisor
}

// meleeDamage 擲骰決定普通攻擊打一下的傷害，countered 代表被玩家的反擊屏障擋下。
func (s *CompanionAISystem) meleeDamage(c *companion, f foe) (damage int32, countered bool) {
	if f.player == nil {
		return s.physicalDamage(c, f, 0), false
	}
	damage, countered = c.strike.meleePlayer(c.body, f.player)
	return companionPvPDamage(s.deps, damage, f.x, f.y, f.mapID), countered
}

// physicalDamage 擲骰決定一次物理攻擊的傷害，0 代表沒打中。
func (s *CompanionAISystem) physicalDamage(c *companion, f foe, leverage int) int32 {
	if f.player != nil {
		return companionPvPDamage(s.deps, c.strike.strikePlayer(c.body, f.player, leverage), f.x, f.y, f.mapID)
	}
	return s.damageTo(c, f, applyNpcWeaponBreakDamage(c.body, c.strike.roll(f.ac, f.reduction, leverage)))
}

// damageTo 扣掉對象的保護與減傷，得到真正造成的傷害。
func (s *CompanionAISystem) damageTo(c *companion, f foe, damage int32) int32 {
	switch {
	case f.npc != nil:
		if npcImmuneToPlayer(s.world.GetByCharID(c.ownerID), f.npc) {
			return 0
		}
	case f.player != nil:
		if playerDamageBlockedBySkm0LikeJava(f.player) {
			return 0
		}
		damage = guardPlayer(f.player, damage)
		return companionPvPDamage(s.deps, damage, f.x, f.y, f.mapID)
	case npcDamageBlockedBySkm0LikeJava(f.other.body):
		return 0
	}
	return damage
}

// hitFoe 讓對象承受傷害。
func (s *CompanionAISystem) hitFoe(c *companion, f foe, damage int32, nearby []*world.PlayerInfo) {
	switch {
	case f.npc != nil:
		s.hitNpc(c, f.npc, damage, nearby)
	case f.player != nil:
		s.hitPlayer(c, f.player, damage)
	default:
		woundCompanion(s.deps, f.other, c.id, damage)
	}
}

// hitPlayer 讓玩家承受寵物或召喚獸的傷害。l1j-tw 只有玩家親自動手才算 PK，
// 所以主人不會變成粉紅名，寵物打死人也不算主人 PK。
func (s *CompanionAISystem) hitPlayer(c *companion, p *world.PlayerInfo, damage int32) {
	if damage <= 0 {
		return
	}
	if p.Sleeped {
		breakPlayerSleepBySkill(p)
	}
	hurtPlayerBy(s.deps, p, damage, hitter{pet: c})
	sendHpUpdate(p.Session, p)
	if p.HP == 0 {
		*c.target = 0
		s.deps.Death.KillPlayerByEffect(p, s.world.GetByCharID(c.ownerID))
	}
}

// companionsJoin 讓攻擊、警戒中的寵物與召喚獸去打主人剛打中的對象（Java: L1PcInstance.setPetTarget）。
func companionsJoin(ws *world.State, master *world.PlayerInfo, targetID int32) {
	for _, pet := range ws.GetPetsByOwner(master.CharID) {
		if !pet.Dead && (pet.Status == world.PetStatusAggressive || pet.Status == world.PetStatusAlert) {
			pet.AggroTarget = targetID
		}
	}
	for _, sum := range ws.GetSummonsByOwner(master.CharID) {
		if !sum.Dead && (sum.Status == world.SummonAggressive || sum.Status == world.SummonAlert) {
			sum.AggroTarget = targetID
		}
	}
}
