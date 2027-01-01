package system

import (
	"cmp"

	"github.com/l1jgo/server/internal/combat"
	"github.com/l1jgo/server/internal/data"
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
// 牠們互相攻擊見 roll（Java: L1Attack.calcNpcNpcHit、calcNpcNpcDamage），打玩家見 strikePlayer。
type npcStrike struct {
	hit   int // 命中：等級加上各種命中加成
	dice  int // 傷害骰的面數，也就是等級
	str   int
	bonus int  // 固定加上的傷害
	night bool // 不死系，夜晚傷害提高一成
}

// roll 打一下並回傳傷害，0 代表沒打中或被完全抵銷。leverage 是技能倍率，10 或 0 代表原本的傷害。
func (a npcStrike) roll(ac int, reduction int32, leverage int) int32 {
	if !a.hits(ac, 0) {
		return 0
	}
	return max(0, a.damage(leverage)-reduction)
}

// hits 判定有沒有打中，dodge 是目標的迴避。
func (a npcStrike) hits(ac, dodge int) bool {
	defense := 10 - ac
	if ac < 0 {
		defense = 10 + world.RandInt(-ac) + 1
	}
	return combat.RollHit(a.hit-1, defense, dodge)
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
	body := petBody(pet)
	strike := monsterStrike(body)
	strike.dice, strike.bonus = int(pet.BaseLevel), body.CurrentDmgBonus()
	return strike
}

func summonStrike(sum *world.SummonInfo) npcStrike {
	body := summonBody(sum)
	strike := monsterStrike(body)
	strike.bonus, strike.night = body.CurrentDmgBonus(), sum.StrongerAtNight
	return strike
}

// petBody 把寵物換算成怪物。l1j-tw 的寵物與召喚獸都繼承 NPC，防禦、魔防與狀態用同一套算法，
// 所以怪物的計算可以直接拿來用。狀態表與本尊共用：對這份資料加減狀態就是對寵物加減狀態。
func petBody(pet *world.PetInfo) *world.NpcInfo {
	if pet.Statuses == nil {
		pet.Statuses = make(map[int32]int)
	}
	return holdBody(&world.NpcInfo{
		ID: pet.ID, NpcID: pet.NpcID, Impl: "L1Pet", GfxID: pet.GfxID, Name: pet.Name, Level: pet.Level,
		X: pet.X, Y: pet.Y, MapID: pet.MapID, ShowID: pet.ShowID, HP: pet.HP, MaxHP: pet.MaxHP, MP: pet.MP, MaxMP: pet.MaxMP,
		AC: pet.AC, MR: pet.MR + int16(pet.MDef), STR: pet.STR + int16(pet.AddStr), DEX: pet.DEX + int16(pet.AddDex),
		HitBonus: int16(pet.HitByWeapon), DmgBonus: pet.Level/16 + int16(pet.DamageByWeapon), DamageReduction: pet.DamageReduction,
		ActiveDebuffs: pet.Statuses, WeaponBroken: pet.WeaponBroken, Ranged: pet.Ranged, MoveSpeed: pet.MoveSpd,
	})
}

// summonBody 把召喚獸換算成怪物，見 petBody。
func summonBody(sum *world.SummonInfo) *world.NpcInfo {
	if sum.Statuses == nil {
		sum.Statuses = make(map[int32]int)
	}
	return holdBody(&world.NpcInfo{
		ID: sum.ID, NpcID: sum.NpcID, Impl: "L1Summon", GfxID: sum.GfxID, Name: sum.Name, Level: sum.Level,
		X: sum.X, Y: sum.Y, MapID: sum.MapID, ShowID: sum.ShowID, HP: sum.HP, MaxHP: sum.MaxHP, MP: sum.MP, MaxMP: sum.MaxMP,
		AC: sum.AC, MR: sum.MR, STR: sum.STR, DEX: sum.DEX, DamageReduction: sum.DamageReduction,
		ActiveDebuffs: sum.Statuses, WeaponBroken: sum.WeaponBroken, Ranged: sum.Ranged, MoveSpeed: sum.MoveSpd,
	})
}

// holdBody 依身上的狀態標出睡眠與麻痺；寵物與召喚獸只記狀態，不另外存這兩個旗標。
func holdBody(body *world.NpcInfo) *world.NpcInfo {
	body.Sleeped, body.Paralyzed = body.HasAnyDebuff(sleepStatuses), body.HasAnyDebuff(holdStatuses)
	return body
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

// companion 是活著的寵物或召喚獸，讓兩者與怪物、玩家互打時走同一套流程。
type companion struct {
	id, ownerID  int32
	npcID, gfxID int32
	x, y         int32
	showID       int32
	mapID        int16
	level        int16
	ac, mr       int
	hp, mp       *int32
	reduction    int32
	maxHP        int32
	strike       npcStrike
	dex          int
	ranged       int16
	atkSpeed     int16
	hasted       bool
	countersHits bool   // 目前的指令允不允許還手
	target       *int32 // 正在打的對象
	weaponBroken *bool
	body         *world.NpcInfo // 換算成怪物的樣子，見 petBody

	pet *world.PetInfo
	sum *world.SummonInfo
}

func petCompanion(pet *world.PetInfo) *companion {
	body := petBody(pet)
	return &companion{
		id: pet.ID, ownerID: pet.OwnerCharID, npcID: pet.NpcID, gfxID: pet.GfxID, x: pet.X, y: pet.Y, mapID: pet.MapID, showID: pet.ShowID,
		level: pet.Level, ac: body.CurrentAC(), mr: body.CurrentMR(), reduction: pet.DamageReduction, weaponBroken: &pet.WeaponBroken, body: body,
		strike: petStrike(pet), dex: body.CurrentDEX(), ranged: pet.Ranged, atkSpeed: pet.AtkSpeed, hasted: pet.SpeedState() == world.NpcSpeedHaste,
		hp: &pet.HP, mp: &pet.MP, maxHP: pet.MaxHP, target: &pet.AggroTarget, pet: pet,
		countersHits: pet.Status == world.PetStatusAggressive || pet.Status == world.PetStatusDefensive || pet.Status == world.PetStatusAlert,
	}
}

func summonCompanion(sum *world.SummonInfo) *companion {
	body := summonBody(sum)
	return &companion{
		id: sum.ID, ownerID: sum.OwnerCharID, npcID: sum.NpcID, gfxID: sum.GfxID, x: sum.X, y: sum.Y, mapID: sum.MapID, showID: sum.ShowID,
		level: sum.Level, ac: body.CurrentAC(), mr: body.CurrentMR(), reduction: sum.DamageReduction, weaponBroken: &sum.WeaponBroken, body: body,
		strike: summonStrike(sum), dex: body.CurrentDEX(), ranged: sum.Ranged, atkSpeed: sum.AtkSpeed,
		hp: &sum.HP, mp: &sum.MP, maxHP: sum.MaxHP, target: &sum.AggroTarget, sum: sum,
		countersHits: sum.Status == world.SummonAggressive || sum.Status == world.SummonDefensive || sum.Status == world.SummonAlert,
	}
}

// fullBody 補上只有模板才有的體型、不死系、弱點與抗性，玩家的武器與魔法傷害會用到。
func (c *companion) fullBody(npcs *data.NpcTable) *world.NpcInfo {
	if npcs == nil {
		return c.body
	}
	if tmpl := npcs.Get(c.npcID); tmpl != nil {
		c.body.Size, c.body.UndeadType, c.body.WeakAttr, c.body.Hard = tmpl.Size, tmpl.UndeadType, tmpl.WeakAttr, tmpl.Hard
		c.body.FireRes, c.body.WaterRes, c.body.WindRes, c.body.EarthRes = tmpl.FireRes, tmpl.WaterRes, tmpl.WindRes, tmpl.EarthRes
	}
	return c.body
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

// nearbyCompanions 回傳附近活著的寵物與召喚獸，範圍技能用。
func nearbyCompanions(ws *world.State, x, y int32, mapID int16, showID int32) []*companion {
	var list []*companion
	for _, pet := range ws.GetNearbyPets(x, y, mapID) {
		if !pet.Dead && pet.ShowID == showID {
			list = append(list, petCompanion(pet))
		}
	}
	for _, sum := range ws.GetNearbySummonsInShow(x, y, mapID, showID) {
		list = append(list, summonCompanion(sum))
	}
	return list
}

// companionCanAttack 回報怪物還能不能當寵物、召喚獸的目標；躲起來的打不到。
func companionCanAttack(npc *world.NpcInfo) bool {
	return npc != nil && !npc.Dead && npc.HiddenStatus == world.NpcHiddenNone
}

// strikeFoe 讓寵物或召喚獸普攻對象一下。
func (s *CompanionAISystem) strikeFoe(c *companion, f foe) {
	damage, countered := s.meleeDamage(c, f)
	nearby := companionViewersAt(s.world, c.x, c.y, c.mapID, c.showID)
	handler.BroadcastToPlayers(nearby, buildNpcAttack(c.id, f.id, damage, calcNpcHeading(c.x, c.y, f.x, f.y)))
	if countered {
		handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(c.id, actionHurt))
		woundCompanion(s.deps, c, f.id, counterBarrierDamage(f.player, s.deps.Items))
		return
	}
	s.hitFoe(c, f, damage, nearby)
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
	npc.ScheduleRespawn()
	ClearHateList(npc)
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(npc.ID, actionDie))
	handler.BroadcastToPlayers(nearby, handler.BuildNpcDeadPack(npc))
}

// woundCompanion 讓寵物或召喚獸受傷：叫醒、通知主人血量，活著就依指令還手，血量歸零就死亡。
// attackerID 是動手的怪物、玩家、寵物或召喚獸。
func woundCompanion(deps *handler.Deps, c *companion, attackerID, damage int32) {
	if damage <= 0 || *c.hp <= 0 || npcDamageBlockedBySkm0LikeJava(c.body) {
		return
	}
	if c.body.Sleeped {
		BreakNpcSleep(c.body, deps.World)
	}
	*c.hp = max(0, *c.hp-damage)
	if master := deps.World.GetByCharID(c.ownerID); master != nil {
		sendCompanionHpMeter(master.Session, c.id, *c.hp, c.maxHP)
	}
	switch {
	case *c.hp > 0:
		if c.countersHits && *c.target == 0 {
			*c.target = attackerID
		}
	case c.pet != nil:
		if deps.PetLife != nil {
			deps.PetLife.PetDie(c.pet)
		}
	default:
		summonDies(deps.World, c.sum)
	}
}

// summonDies 處理召喚獸戰死：技能召喚的直接消失，馴服的怪物留下屍體一段時間。
func summonDies(ws *world.State, sum *world.SummonInfo) {
	sum.HP, sum.AggroTarget = 0, 0
	sum.Statuses, sum.WeaponBroken = nil, false
	if !sum.Tamed {
		removeSummon(ws, sum)
		return
	}
	sum.Dead, sum.TimerTicks = true, summonCorpseTicks
	ws.SummonDied(sum)
	handler.BroadcastToPlayers(companionViewersAt(ws, sum.X, sum.Y, sum.MapID, sum.ShowID), handler.BuildActionGfx(sum.ID, actionDie))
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
