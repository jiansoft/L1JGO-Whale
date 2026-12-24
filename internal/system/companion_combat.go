package system

import (
	"cmp"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

const (
	actionDie         byte  = 8
	summonVanishGfx   int32 = 169    // 召喚獸消失的特效
	summonCorpseTicks       = 10 * 5 // 馴服的怪物死亡後屍體留 10 秒（Java: NpcDeletionTime）

	defaultCompanionAttackTicks = 10
)

// npcStrike 是怪物、寵物或召喚獸物理攻擊的數值。
// 牠們互相攻擊用同一套公式（Java: L1Attack.calcNpcNpcHit、calcNpcNpcDamage）；
// 怪物打玩家是另一套，見 combat.NpcMelee。
type npcStrike struct {
	hit   int // 命中：等級加上各種命中加成
	dice  int // 傷害骰的面數，也就是等級
	str   int
	bonus int  // 固定加上的傷害
	night bool // 不死系，夜晚傷害提高一成
}

// roll 打一下並回傳傷害，0 代表沒打中或被完全抵銷。leverage 是技能倍率，10 或 0 代表原本的傷害。
func (a npcStrike) roll(ac int, reduction int32, leverage int) int32 {
	defense := 10 - ac
	if ac < 0 {
		defense = 10 + world.RandInt(-ac) + 1
	}
	// 骰到 1 一定失手，骰到 20 一定命中
	d20 := world.RandInt(20) + 1
	if d20 == 1 || d20 < 20 && a.hit+d20-1 <= defense {
		return 0
	}
	return max(0, a.damage(leverage)-reduction)
}

// damage 擲出打中時的傷害，還沒扣減傷（Java: L1Attack 的 calcNpcPcDamage、calcNpcNpcDamage）。
func (a npcStrike) damage(leverage int) int32 {
	damage := world.RandInt(a.dice) + a.str/2 + 1 + a.bonus
	if a.night && world.GameTimeNow().IsNight() {
		damage = damage * 11 / 10
	}
	return int32(damage * cmp.Or(leverage, 10) / 10)
}

func monsterStrike(npc *world.NpcInfo) npcStrike {
	return npcStrike{
		hit: int(npc.Level) + npc.CurrentHitBonus(), dice: int(npc.Level), str: npc.CurrentSTR(),
		night: npc.StrongerAtNight(),
	}
}

// petStrike 的傷害骰看模板等級，目前等級每 16 級多 1 點。
func petStrike(pet *world.PetInfo) npcStrike {
	return npcStrike{
		hit: int(pet.Level) + pet.HitByWeapon, dice: int(pet.BaseLevel), str: int(pet.STR) + pet.AddStr,
		bonus: int(pet.Level)/16 + pet.DamageByWeapon,
	}
}

func summonStrike(sum *world.SummonInfo) npcStrike {
	return npcStrike{hit: int(sum.Level), dice: int(sum.Level), str: int(sum.STR), night: sum.StrongerAtNight}
}

// companionAttackTicks 是寵物、召喚獸攻擊一次的 tick 數。
func companionAttackTicks(millis int, hasted bool) int {
	if millis <= 0 {
		return defaultCompanionAttackTicks
	}
	if hasted {
		millis -= millis / 4
	}
	return max(minNpcAttackTicks, millis/world.TickMillis)
}

// companion 是活著的寵物或召喚獸，讓兩者與怪物互打時走同一套流程。
type companion struct {
	id, ownerID  int32
	npcID, gfxID int32
	x, y         int32
	mapID        int16
	showID       int32
	level        int16
	ac, mr       int
	reduction    int32
	hp, mp       *int32
	maxHP        int32
	strike       npcStrike
	dex          int
	ranged       int16
	atkSpeed     int16
	hasted       bool
	target       *int32 // 正在打的怪物
	countersHits bool   // 目前的指令允不允許還手

	pet *world.PetInfo
	sum *world.SummonInfo
}

func petCompanion(pet *world.PetInfo) *companion {
	return &companion{
		id: pet.ID, ownerID: pet.OwnerCharID, npcID: pet.NpcID, gfxID: pet.GfxID, x: pet.X, y: pet.Y, mapID: pet.MapID, showID: pet.ShowID,
		level: pet.Level, ac: int(pet.AC), mr: int(pet.MR) + pet.MDef, reduction: pet.DamageReduction,
		strike: petStrike(pet), dex: int(pet.DEX) + pet.AddDex, ranged: pet.Ranged, atkSpeed: pet.AtkSpeed, hasted: pet.MoveSpeed == 1,
		hp: &pet.HP, mp: &pet.MP, maxHP: pet.MaxHP, target: &pet.AggroTarget, pet: pet,
		countersHits: pet.Status == world.PetStatusAggressive || pet.Status == world.PetStatusDefensive || pet.Status == world.PetStatusAlert,
	}
}

func summonCompanion(sum *world.SummonInfo) *companion {
	return &companion{
		id: sum.ID, ownerID: sum.OwnerCharID, npcID: sum.NpcID, gfxID: sum.GfxID, x: sum.X, y: sum.Y, mapID: sum.MapID, showID: sum.ShowID,
		level: sum.Level, ac: int(sum.AC), mr: int(sum.MR), reduction: sum.DamageReduction,
		strike: summonStrike(sum), dex: int(sum.DEX), ranged: sum.Ranged, atkSpeed: sum.AtkSpeed,
		hp: &sum.HP, mp: &sum.MP, maxHP: sum.MaxHP, target: &sum.AggroTarget, sum: sum,
		countersHits: sum.Status == world.SummonAggressive || sum.Status == world.SummonDefensive || sum.Status == world.SummonAlert,
	}
}

// findCompanion 找出活著的寵物或召喚獸，找不到回傳 nil。
func findCompanion(ws *world.State, id int32) *companion {
	if pet := ws.GetPet(id); pet != nil && !pet.Dead {
		return petCompanion(pet)
	}
	if sum := ws.GetSummon(id); sum != nil && !sum.Dead {
		return summonCompanion(sum)
	}
	return nil
}

// nearbyCompanions 回傳怪物附近活著的寵物與召喚獸，範圍技能用。
func nearbyCompanions(ws *world.State, npc *world.NpcInfo) []*companion {
	var list []*companion
	for _, pet := range ws.GetNearbyPets(npc.X, npc.Y, npc.MapID) {
		if !pet.Dead && pet.ShowID == npc.ShowID {
			list = append(list, petCompanion(pet))
		}
	}
	for _, sum := range ws.GetNearbySummonsInShow(npc.X, npc.Y, npc.MapID, npc.ShowID) {
		list = append(list, summonCompanion(sum))
	}
	return list
}

// companionCanAttack 回報怪物還能不能當寵物、召喚獸的目標；躲起來的打不到。
func companionCanAttack(npc *world.NpcInfo) bool {
	return npc != nil && !npc.Dead && npc.HiddenStatus == world.NpcHiddenNone
}

// strikeNpc 讓寵物或召喚獸普攻怪物一下。
func (s *CompanionAISystem) strikeNpc(c *companion, npc *world.NpcInfo) {
	damage := s.damageAllowed(c, npc, c.strike.roll(npc.CurrentAC(), npc.DamageReduction, 0))
	nearby := companionViewersAt(s.world, c.x, c.y, c.mapID, c.showID)
	handler.BroadcastToPlayers(nearby, buildNpcAttack(c.id, npc.ID, damage, calcNpcHeading(c.x, c.y, npc.X, npc.Y)))
	s.hitNpc(c, npc, damage, nearby)
}

// damageAllowed 把傷不了的怪物的傷害歸零。
func (s *CompanionAISystem) damageAllowed(c *companion, npc *world.NpcInfo, damage int32) int32 {
	if npcImmuneToPlayer(s.world.GetByCharID(c.ownerID), npc) {
		return 0
	}
	return damage
}

// hitNpc 讓怪物承受寵物或召喚獸的傷害，並結算仇恨與死亡。
func (s *CompanionAISystem) hitNpc(c *companion, npc *world.NpcInfo, damage int32, nearby []*world.PlayerInfo) {
	ws := s.world
	npc.HP = max(0, npc.HP-damage)
	addCompanionHate(npc, c.ownerID, c.id, damage)
	if damage > 0 && npc.Sleeped {
		BreakNpcSleep(npc, ws)
	}
	if npc.HP > 0 {
		if damage > 0 {
			TryNpcHideOnDamageLikeJava(npc, ws)
		}
		return
	}

	if *c.target == npc.ID {
		*c.target = 0
	}
	if master := ws.GetByCharID(c.ownerID); master != nil {
		handleNpcDeath(npc, master, nearby, s.deps) // 寵物的經驗也在這裡依仇恨份額發放
		return
	}
	if transformNpc(npc, nearby, s.deps) {
		return
	}
	// 主人離線：只做基本的死亡處理，沒有經驗與掉落
	npc.Dead = true
	ws.NpcDied(npc)
	npc.DeleteTimer = 50
	if npc.RespawnDelay > 0 {
		npc.RespawnTimer = npc.RespawnDelay * 5
	}
	ClearHateList(npc)
	for _, viewer := range nearby {
		handler.SendActionGfx(viewer.Session, npc.ID, actionDie)
		handler.SendNpcDeadPack(viewer.Session, npc)
	}
}

// hurtCompanion 讓寵物或召喚獸受傷：通知主人血量，活著就依指令還手，血量歸零就死亡。
func (s *NpcAISystem) hurtCompanion(npc *world.NpcInfo, c *companion, damage int32) {
	if damage <= 0 || *c.hp <= 0 {
		return
	}
	*c.hp = max(0, *c.hp-damage)
	if master := s.world.GetByCharID(c.ownerID); master != nil {
		sendCompanionHpMeter(master.Session, c.id, *c.hp, c.maxHP)
	}
	switch {
	case *c.hp > 0:
		if c.countersHits && *c.target == 0 {
			*c.target = npc.ID
		}
	case c.pet != nil:
		if s.deps.PetLife != nil {
			s.deps.PetLife.PetDie(c.pet)
		}
	default:
		summonDies(s.world, c.sum)
	}
}

// summonDies 處理召喚獸戰死：技能召喚的直接消失，馴服的怪物留下屍體一段時間。
func summonDies(ws *world.State, sum *world.SummonInfo) {
	sum.HP, sum.AggroTarget, sum.AggroPlayerID = 0, 0, 0
	if !sum.Tamed {
		removeSummon(ws, sum)
		return
	}
	sum.Dead, sum.TimerTicks = true, summonCorpseTicks
	ws.SummonDied(sum)
	for _, viewer := range companionViewersAt(ws, sum.X, sum.Y, sum.MapID, sum.ShowID) {
		handler.SendActionGfx(viewer.Session, sum.ID, actionDie)
	}
}

// removeSummon 讓召喚獸從世界消失；屍體消失時沒有特效。
func removeSummon(ws *world.State, sum *world.SummonInfo) {
	if ws.RemoveSummon(sum.ID) == nil {
		return
	}
	for _, viewer := range companionViewersAt(ws, sum.X, sum.Y, sum.MapID, sum.ShowID) {
		if !sum.Dead {
			sendCompanionSoundEffect(viewer.Session, sum.ID, summonVanishGfx)
		}
		sendCompanionRemove(viewer.Session, sum.ID)
	}
}
