package system

import (
	"fmt"

	"github.com/l1jgo/server/internal/core/event"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// DeathSystem 處理玩家死亡與重生邏輯。
type DeathSystem struct {
	deps *handler.Deps
}

func NewDeathSystem(deps *handler.Deps) *DeathSystem {
	return &DeathSystem{deps: deps}
}

const tombEffectDurationTicks = 300 * groundEffectTickSec

// ==================== 玩家死亡 ====================

// KillPlayer implements handler.DeathManager — 處理非玩家造成的死亡；cause 是死因，只寫進日誌。
func (s *DeathSystem) KillPlayer(player *world.PlayerInfo, cause string) {
	s.kill(player, nil, false, cause)
}

// KillPlayerBy implements handler.DeathManager — 處理玩家死亡；killer 為最後一擊的玩家，沒有則為 nil。
func (s *DeathSystem) KillPlayerBy(player, killer *world.PlayerInfo) {
	s.kill(player, killer, true, "玩家 "+killerName(killer))
}

// KillPlayerByEffect implements handler.DeathManager — 火牢、立方等地面效果造成的死亡。
// 不算施放者 PK，否則別人故意走進來就能害人（Java: 兇手是 L1EffectInstance）。
func (s *DeathSystem) KillPlayerByEffect(player, owner *world.PlayerInfo) {
	s.kill(player, owner, false, "寵物、召喚獸或地面效果，主人是 "+killerName(owner))
}

// killerName 是寫進日誌的名字；打死人之後可能已經離線。
func killerName(killer *world.PlayerInfo) string {
	if killer == nil {
		return "不明"
	}
	return killer.Name
}

func (s *DeathSystem) kill(player, killer *world.PlayerInfo, pk bool, cause string) {
	if player.Dead {
		return
	}
	if killer == player {
		killer = nil
	}
	handler.CancelTradeIfActive(player, s.deps) // 先把交易視窗裡的東西拿回來，不然不會噴（Java: Death.run）
	player.GresValid = false                    // 這次死亡扣了經驗才允許終極返生術找回（Java: setGresValid）

	// 決鬥死亡：清除雙方決鬥狀態（在其他處理之前）；決鬥死亡不扣經驗（Java Death.run）
	// 決鬥中被其他人或怪物打死照常處罰
	byRival := killer != nil && player.FightId == killer.CharID
	isDuel := handler.ClearDuelOnDeath(player, s.deps.World) && byRival

	player.Dead = true
	player.HP = 0

	// 清除限時地圖計時器（Java: MapTimerThread.TIMINGMAP.remove）
	if player.MapTimerGroupIdx > 0 {
		player.MapTimerGroupIdx = -1
		player.MapTimerRemaining = 0
		handler.SendMapTimer(player.Session, 0) // 告知客戶端清除倒計時
	}

	if s.deps.War != nil {
		s.deps.War.LeaderDied(player)
	}

	// 死亡玩家不再佔用格子
	s.deps.World.VacateEntity(player.MapID, player.X, player.Y, player.CharID)

	// 廣播死亡動畫
	nearby := s.deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, 0, player.ShowID)
	for _, viewer := range nearby {
		handler.SendActionGfx(viewer.Session, player.CharID, 8) // ACTION_Die = 8
	}
	handler.SendActionGfx(player.Session, player.CharID, 8)
	if s.deps.Config != nil && s.deps.Config.Gameplay.EnableTombEffect {
		s.spawnPlayerTomb(player)
	}

	// 死亡時清除所有毒和詛咒
	if player.PoisonType != 0 {
		CurePoison(player, s.deps)
	}
	if player.CurseType != 0 {
		CureCurseParalysis(player, s.deps)
	}

	// 清除所有 buff（死亡時無例外全清，含不可取消的）
	if s.deps.Skill != nil {
		s.deps.Skill.ClearAllBuffsOnDeath(player)
	}

	// 發送 HP 更新（0）
	handler.SendHpUpdate(player.Session, player)

	if !isDuel && !PvPDeathExempt(player, killer, s.deps) {
		s.applyDeathPenalty(player, killer, pk && killer != nil)
	}

	// 發出 PlayerDied 事件（下一 tick 可讀取）
	if s.deps.Bus != nil {
		event.Emit(s.deps.Bus, event.PlayerDied{
			CharID: player.CharID,
			MapID:  player.MapID,
			X:      player.X,
			Y:      player.Y,
		})
	}

	s.deps.Log.Info(fmt.Sprintf("玩家死亡  角色=%s  x=%d  y=%d  地圖=%d  死因=%s", player.Name, player.X, player.Y, player.MapID, cause))
}

// ==================== 死亡重生 ====================

// ProcessRestart implements handler.DeathManager — 處理死亡後重生。
func (s *DeathSystem) ProcessRestart(sess *net.Session, player *world.PlayerInfo) {
	if !player.Dead {
		return
	}

	s.ClearPlayerTomb(player)

	// 復活
	player.Dead = false
	player.LastMoveTime = 0 // 重置速度驗證
	player.HP = int32(player.Level)
	if player.HP < 1 {
		player.HP = 1
	}
	if player.HP > player.MaxHP {
		player.HP = player.MaxHP
	}
	player.MP = int32(player.Level / 2)
	if player.MP > player.MaxMP {
		player.MP = player.MaxMP
	}
	player.Food = int16(s.deps.Config.Gameplay.InitialFood)
	player.Dirty = true

	// 取得重生位置（Lua: scripts/world/respawn.lua）
	rx, ry, rmap := getBackLocation(player.MapID, s.deps)
	if player.HellTime > 0 { // 刑期未滿的在地獄復活
		rx, ry, rmap = handler.HellX, handler.HellY, handler.HellMapID
	}

	// 清除舊格子碰撞
	if s.deps.MapData != nil {
		s.deps.MapData.SetImpassable(player.MapID, player.X, player.Y, false)
	}

	// 廣播從舊位置移除
	nearby := s.deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, sess.ID, player.ShowID)
	for _, other := range nearby {
		handler.SendRemoveObject(other.Session, player.CharID)
	}

	// 移動到重生點
	player.ShowID = handler.SceneOn(player, rmap, s.deps)
	s.deps.World.UpdatePosition(sess.ID, rx, ry, rmap, 0)

	// 標記新格子
	if s.deps.MapData != nil {
		s.deps.MapData.SetImpassable(rmap, rx, ry, true)
	}

	// 發送地圖 ID（依 MapData 查 underwater 設定 + 玩家 WaterOff 偏好）
	handler.SendMapIDForPlayer(sess, player, rmap, s.deps)

	// 重生後重設限時地圖計時器（Java: Teleportation 中的 isTimingMap 檢查）
	if s.deps.MapTimer != nil {
		s.deps.MapTimer.OnEnterTimedMap(player, rmap)
	}

	// 發送自身角色封包
	handler.SendPutObject(sess, player)

	// 發送狀態更新
	handler.SendPlayerStatus(sess, player)

	// 重置 Known 集合
	if player.Known == nil {
		player.Known = world.NewKnownEntities()
	} else {
		player.Known.Reset()
	}

	// 發送附近玩家 + 填入 Known
	newNearby := s.deps.World.GetNearbyPlayersInShow(rx, ry, rmap, sess.ID, player.ShowID)
	for _, other := range newNearby {
		if other.CanSee(player) {
			handler.ShowPlayer(other, player, s.deps.World)
		}
		if player.CanSee(other) {
			handler.ShowPlayer(player, other, s.deps.World)
			player.Known.Players[other.CharID] = world.KnownPos{X: other.X, Y: other.Y}
		}
	}

	// 發送附近 NPC + 填入 Known
	nearbyNpcs := s.deps.World.GetNearbyNpcsInShow(rx, ry, rmap, player.ShowID)
	for _, npc := range nearbyNpcs {
		handler.SendNpcPack(sess, npc)
		player.Known.Npcs[npc.ID] = world.KnownPos{X: npc.X, Y: npc.Y}
	}

	// 發送附近地面物品 + 填入 Known
	nearbyGnd := s.deps.World.GetNearbyGroundItemsInShow(rx, ry, rmap, player.ShowID)
	for _, g := range nearbyGnd {
		handler.SendDropItem(sess, g)
		player.Known.GroundItems[g.ID] = world.KnownPos{X: g.X, Y: g.Y}
	}

	// 發送附近召喚獸 + 填入 Known
	nearbySums := s.deps.World.GetNearbySummonsInShow(rx, ry, rmap, player.ShowID)
	for _, sum := range nearbySums {
		isOwner := sum.OwnerCharID == player.CharID
		masterName := ""
		if m := s.deps.World.GetByCharID(sum.OwnerCharID); m != nil {
			masterName = m.Name
		}
		handler.SendSummonPack(sess, sum, isOwner, masterName)
		player.Known.Summons[sum.ID] = world.KnownPos{X: sum.X, Y: sum.Y}
	}

	// 發送附近魔法娃娃 + 填入 Known
	nearbyDolls := s.deps.World.GetNearbyDollsInShow(rx, ry, rmap, player.ShowID)
	for _, doll := range nearbyDolls {
		masterName := ""
		if m := s.deps.World.GetByCharID(doll.OwnerCharID); m != nil {
			masterName = m.Name
		}
		handler.SendDollPack(sess, doll, masterName)
		player.Known.Dolls[doll.ID] = world.KnownPos{X: doll.X, Y: doll.Y}
	}

	// 發送附近隨身祭司 + 填入 Known
	nearbyHierarchs := s.deps.World.GetNearbyHierarchsInShow(rx, ry, rmap, player.ShowID)
	for _, h := range nearbyHierarchs {
		masterName := ""
		if m := s.deps.World.GetByCharID(h.OwnerCharID); m != nil {
			masterName = m.Name
		}
		handler.SendHierarchPack(sess, h, masterName)
		player.Known.Hierarchs[h.ID] = world.KnownPos{X: h.X, Y: h.Y}
	}

	// 發送附近隨從 + 填入 Known
	nearbyFollowers := s.deps.World.GetNearbyFollowersInShow(rx, ry, rmap, player.ShowID)
	for _, f := range nearbyFollowers {
		handler.SendFollowerPack(sess, f)
		player.Known.Followers[f.ID] = world.KnownPos{X: f.X, Y: f.Y}
	}

	// 發送附近寵物 + 填入 Known
	nearbyPets := s.deps.World.GetNearbyPetsInShow(rx, ry, rmap, player.ShowID)
	for _, pet := range nearbyPets {
		isOwner := pet.OwnerCharID == player.CharID
		masterName := ""
		if m := s.deps.World.GetByCharID(pet.OwnerCharID); m != nil {
			masterName = m.Name
		}
		handler.SendPetPack(sess, pet, isOwner, masterName)
		player.Known.Pets[pet.ID] = world.KnownPos{X: pet.X, Y: pet.Y}
	}

	// 發送附近門 + 填入 Known
	nearbyDoors := s.deps.World.GetNearbyDoors(rx, ry, rmap)
	for _, d := range nearbyDoors {
		handler.SendDoorPerceive(sess, d)
		player.Known.Doors[d.ID] = world.KnownPos{X: d.X, Y: d.Y}
	}

	// 發送天氣
	handler.SendWeather(sess, s.deps.World.Weather)
	handler.SendHellTime(player)

	s.deps.Log.Info(fmt.Sprintf("玩家重新開始  角色=%s  x=%d  y=%d  地圖=%d", player.Name, rx, ry, rmap))
}

// ==================== 內部輔助函式 ====================

// ClearPlayerTomb implements handler.DeathManager — 清除死亡時生成的墓碑。
func (s *DeathSystem) ClearPlayerTomb(player *world.PlayerInfo) {
	if s == nil || s.deps == nil {
		return
	}
	clearPlayerTomb(s.deps.World, player)
}

func (s *DeathSystem) spawnPlayerTomb(player *world.PlayerInfo) {
	if s == nil || s.deps == nil || s.deps.World == nil || player == nil {
		return
	}
	if player.TombEffectID != 0 {
		clearPlayerTomb(s.deps.World, player)
	}
	tomb := &world.GroundEffect{
		ID:           world.NextGroundEffectID(),
		NpcID:        world.TombEffectNpcID,
		GfxID:        world.TombEffectGfxID,
		Type:         world.GroundEffectTomb,
		X:            player.X,
		Y:            player.Y,
		MapID:        player.MapID,
		ShowID:       player.ShowID,
		OwnerCharID:  player.CharID,
		OwnerSession: player.SessionID,
		OwnerName:    player.Name,
		OwnerIntel:   player.Intel,
		OwnerClanID:  player.ClanID,
		Lawful:       player.Lawful,
		TicksLeft:    tombEffectDurationTicks,
	}
	s.deps.World.AddGroundEffect(tomb)
	player.TombEffectID = tomb.ID

	nearby := s.deps.World.GetNearbyPlayersInShow(tomb.X, tomb.Y, tomb.MapID, 0, tomb.ShowID)
	actionData := handler.BuildActionGfx(tomb.ID, 4) // yiwei: gfx 13600 墓碑生成後播放 action 4
	for _, viewer := range nearby {
		handler.SendGroundEffectPack(viewer.Session, tomb)
		viewer.Session.Send(actionData)
		if viewer.Known != nil {
			viewer.Known.GroundEffects[tomb.ID] = world.KnownPos{X: tomb.X, Y: tomb.Y}
		}
	}
}

func clearPlayerTomb(ws *world.State, player *world.PlayerInfo) {
	if ws == nil || player == nil || player.TombEffectID == 0 {
		return
	}
	tombID := player.TombEffectID
	player.TombEffectID = 0
	tomb := ws.RemoveGroundEffect(tombID)
	if tomb == nil {
		return
	}
	nearby := ws.GetNearbyPlayersInShow(tomb.X, tomb.Y, tomb.MapID, 0, tomb.ShowID)
	actionData := handler.BuildActionGfx(tomb.ID, 8)
	removeData := handler.BuildRemoveObject(tomb.ID)
	for _, viewer := range nearby {
		viewer.Session.Send(actionData)
		viewer.Session.Send(removeData)
		if viewer.Known != nil {
			delete(viewer.Known.GroundEffects, tomb.ID)
		}
	}
}

// PvPDeathExempt 在安全區或戰鬥區被玩家打死，且雙方不在同一座城的攻城戰中時，
// 不扣經驗、不噴裝、不算 PK（Java: getZoneType() != 0 + isInWarAreaAndWarTime）。
func PvPDeathExempt(victim, killer *world.PlayerInfo, deps *handler.Deps) bool {
	if killer == nil || killer == victim || deps.MapData == nil {
		return false
	}
	if deps.MapData.IsNormalZone(victim.MapID, victim.X, victim.Y) {
		return false
	}
	id := castleWarAt(victim, deps)
	return id == 0 || id != castleWarAt(killer, deps)
}

// NoviceProtected 新手保護：被高出設定等級的玩家打死時不扣經驗、不噴裝（Java: STATUS_NOVICE）。
func NoviceProtected(victim, killer *world.PlayerInfo, deps *handler.Deps) bool {
	if killer == nil || deps.Config == nil {
		return false
	}
	g := deps.Config.Gameplay
	return g.NoviceProtection && int(victim.Level) <= g.NoviceMaxLevel &&
		int(killer.Level) > int(victim.Level)+g.NoviceLevelRange
}

// inCastleWar 角色在正在攻城的城堡範圍內死亡不扣經驗（Java: castleWarResult）。
func inCastleWar(p *world.PlayerInfo, deps *handler.Deps) bool {
	return castleWarAt(p, deps) != 0
}

// castleWarAt 回傳角色所在、且正在攻城戰中的城堡 ID；不在攻城範圍內回傳 0。
func castleWarAt(p *world.PlayerInfo, deps *handler.Deps) int32 {
	return castleWarAtPoint(p.X, p.Y, p.MapID, deps)
}

func castleWarAtPoint(x, y int32, mapID int16, deps *handler.Deps) int32 {
	if deps.Castles == nil || deps.Castle == nil {
		return 0
	}
	id := deps.Castles.GetCastleIDByArea(x, y, mapID)
	if id == 0 || !deps.Castle.IsWarNow(id) {
		return 0
	}
	return id
}

// mapDeathPenaltyEnabled 對齊 Java L1Map.isEnabledDeathPenalty（maps.penalty 欄位）。
// 查不到地圖資料時視為有懲罰。
func mapDeathPenaltyEnabled(mapID int16, deps *handler.Deps) bool {
	if deps.MapData == nil {
		return true
	}
	info := deps.MapData.GetInfo(mapID)
	if info == nil {
		return true
	}
	return info.Penalty
}

// applyDeathExpPenalty 對齊 Java L1PcInstance.deathPenalty + onChangeExp：
// 依 Lua 公式扣經驗（下一級所需經驗 × 比例），經驗不足當前等級門檻時降級。
// 回傳是否真的扣了經驗。
func applyDeathExpPenalty(player *world.PlayerInfo, deps *handler.Deps) bool {
	repairLegacyExp(player, deps)
	penalty := deps.Scripting.CalcDeathExpPenalty(int(player.Level), int(player.Exp))
	if penalty <= 0 {
		return false
	}
	player.Exp = clampPlayerExp(player.Exp, -int32(penalty))
	player.Dirty = true
	gap := syncLevelWithExp(player, deps)
	handler.SendExpUpdate(player.Session, player.Level, player.Exp)
	afterLevelChange(player, gap, deps)
	return true
}

// getBackLocation 透過 Lua 取得重生座標。
func getBackLocation(mapID int16, deps *handler.Deps) (int32, int32, int16) {
	loc := deps.Scripting.GetRespawnLocation(int(mapID))
	if loc != nil {
		return int32(loc.X), int32(loc.Y), int16(loc.Map)
	}
	return 33084, 33391, 4
}
