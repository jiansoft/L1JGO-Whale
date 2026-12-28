package system

import (
	"math/rand/v2"
	"slices"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// bossRetryDelay 是找不到落點或附近有玩家時的重試間隔（Java: L1Spawn 3 秒）。
const bossRetryDelay = 3 * time.Second

// bossSlot 是一個重生點的排程狀態。
type bossSlot struct {
	spawn   data.BossSpawn
	cycle   *data.BossCycle
	round   int64            // 目前排定或存活中的那一輪
	at      time.Time        // 下次出現時間；alive 非空時無意義
	alive   []*world.NpcInfo // 本輪生成的 Boss 本體
	members []*world.NpcInfo // 本輪生成的所有 NPC（含群體隨從），下一輪前清掉
}

// BossSpawnSystem 依週期生成 Boss。Boss 本身 RespawnDelay=0，不走一般重生流程。
// Java ref: L1BossSpawn / L1BossCycle。Phase 2 (Update)。
type BossSpawnSystem struct {
	world *world.State
	maps  *data.MapDataTable
	deps  *handler.Deps
	slots []*bossSlot
	now   func() time.Time
}

func NewBossSpawnSystem(ws *world.State, maps *data.MapDataTable, deps *handler.Deps, table *data.BossSpawnTable) *BossSpawnSystem {
	s := &BossSpawnSystem{world: ws, maps: maps, deps: deps, now: time.Now}
	now := s.now()
	for _, spawn := range table.Spawns {
		if spawn.Percentage <= 0 || spawn.Count <= 0 {
			continue
		}
		if deps.Npcs.Get(spawn.NpcID) == nil {
			deps.Log.Warn("Boss 生成略過：找不到 NPC 樣板", zap.Int32("npc_id", spawn.NpcID))
			continue
		}
		slot := &bossSlot{spawn: spawn, cycle: table.Cycle(spawn.Cycle)}
		slot.scheduleFirst(now, table.InitSpawn)
		s.slots = append(s.slots, slot)
	}
	return s
}

func (s *BossSpawnSystem) Phase() coresys.Phase { return coresys.PhaseUpdate }

// Count 回傳排程中的重生點數量。
func (s *BossSpawnSystem) Count() int { return len(s.slots) }

func (s *BossSpawnSystem) Update(_ time.Duration) {
	now := s.now()
	for _, slot := range s.slots {
		if len(slot.alive) > 0 {
			if slices.ContainsFunc(slot.alive, func(n *world.NpcInfo) bool { return !n.Dead && s.world.GetNpc(n.ID) == n }) {
				continue
			}
			slot.alive = nil
			slot.scheduleNext(now)
		}
		if now.Before(slot.at) || slices.ContainsFunc(slot.members, corpsePending) {
			continue
		}
		s.clear(slot)
		s.spawn(slot, now)
	}
}

func corpsePending(n *world.NpcInfo) bool { return n.Dead && n.DeleteTimer > 0 }

// scheduleFirst 排定啟動後的第一次出現。
func (b *bossSlot) scheduleFirst(now time.Time, initSpawn bool) {
	round := b.cycle.Latest(now)
	if _, end := b.cycle.Window(round); now.After(end) {
		round++
	}
	if !initSpawn || !b.roll() {
		b.schedule(round + 1)
		return
	}
	b.pick(round)
}

// scheduleNext 排定 Boss 死亡後的下一次出現：下一輪；若已經跨到更新的輪次，就用目前這一輪。
func (b *bossSlot) scheduleNext(now time.Time) {
	b.schedule(max(b.round+1, b.cycle.Latest(now)))
}

// schedule 從 round 起找出第一個通過出現機率的輪次。
func (b *bossSlot) schedule(round int64) {
	for !b.roll() {
		round++
	}
	b.pick(round)
}

func (b *bossSlot) roll() bool { return rand.IntN(100) < b.spawn.Percentage }

// pick 在該輪時段內隨機挑一個時間（精度為秒）。
func (b *bossSlot) pick(round int64) {
	from, to := b.cycle.Window(round)
	b.round = round
	b.at = from
	if secs := int64(to.Sub(from) / time.Second); secs > 0 {
		b.at = from.Add(time.Duration(rand.Int64N(secs)) * time.Second)
	}
}

// clear 移除上一輪殘留的 NPC（屍體與沒被清掉的隨從）。
func (s *BossSpawnSystem) clear(slot *bossSlot) {
	for _, npc := range slot.members {
		if s.world.GetNpc(npc.ID) != npc {
			continue
		}
		if !npc.Dead {
			if s.maps != nil {
				s.maps.SetImpassable(npc.MapID, npc.X, npc.Y, false)
			}
			nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
			handler.BroadcastToPlayers(nearby, handler.BuildRemoveObject(npc.ID))
		}
		s.world.RemoveNpc(npc.ID)
	}
	slot.members = nil
}

func (s *BossSpawnSystem) spawn(slot *bossSlot, now time.Time) {
	sp := slot.spawn
	tmpl := s.deps.Npcs.Get(sp.NpcID)
	mapID := sp.MapID
	if sp.MapRandom > 1 {
		mapID += int16(rand.IntN(sp.MapRandom))
	}
	rule := NpcSpawnRule{
		MapID: mapID, X: sp.X, Y: sp.Y, Count: 1,
		RandomX: sp.RandomX, RandomY: sp.RandomY,
		LocX1: sp.LocX1, LocY1: sp.LocY1, LocX2: sp.LocX2, LocY2: sp.LocY2,
		RespawnScreen: sp.RespawnScreen,
	}
	for range sp.Count {
		x, y, ok := s.findPoint(rule)
		if !ok || (!sp.RespawnScreen && len(s.world.GetNearbyPlayersInShow(x, y, mapID, 0, 0)) > 0) {
			break
		}
		npc := world.NewNpc(tmpl, x, y, mapID, sp.Heading, s.deps.SprTable)
		ApplyNpcSpawnRule(npc, rule)
		ApplyNpcInitialHideLikeJava(npc)
		npc.Boss = true
		npc.MobGroupID = sp.GroupID
		npc.RoamLimit, npc.StandStill = sp.RoamLimit, sp.StandStill
		s.add(npc)
		slot.alive = append(slot.alive, npc)
		slot.members = append(slot.members, npc)
		slot.members = append(slot.members, s.spawnGroup(npc)...)
	}
	if len(slot.alive) == 0 {
		slot.at = now.Add(bossRetryDelay)
		return
	}
	s.deps.Log.Info("Boss 出現", zap.String("name", tmpl.Name), zap.Int16("map_id", mapID))
}

// spawnGroup 生成 Boss 的群體隨從並回傳它們。
func (s *BossSpawnSystem) spawnGroup(leader *world.NpcInfo) []*world.NpcInfo {
	if leader.MobGroupID <= 0 || s.deps.MobGroups == nil {
		return nil
	}
	group := s.deps.MobGroups.Get(leader.MobGroupID)
	if group == nil {
		return nil
	}
	info := &world.MobGroupInfo{
		Leader:             leader,
		Members:            []*world.NpcInfo{leader},
		RemoveGroupOnDeath: group.RemoveGroupIfLeaderDie,
	}
	leader.GroupInfo = info
	for _, minion := range group.Minions {
		tmpl := s.deps.Npcs.Get(minion.NpcID)
		if tmpl == nil {
			continue
		}
		for range minion.Count {
			rule := NpcSpawnRule{
				MapID: leader.MapID, X: leader.X, Y: leader.Y,
				LocX1: leader.X - 2, LocY1: leader.Y - 2, LocX2: leader.X + 3, LocY2: leader.Y + 3,
			}
			x, y, ok := s.findPoint(rule)
			if !ok {
				continue
			}
			mob := world.NewNpc(tmpl, x, y, leader.MapID, leader.Heading, s.deps.SprTable)
			mob.IsMinion = true
			mob.RoamLimit, mob.StandStill = leader.RoamLimit, leader.StandStill
			mob.GroupInfo = info
			ApplyNpcMinionHideLikeJava(mob, leader)
			s.add(mob)
			info.Members = append(info.Members, mob)
		}
	}
	return info.Members[1:]
}

// findPoint 找落點；沒有地圖資料時傳 nil 介面，避免 typed nil。
func (s *BossSpawnSystem) findPoint(rule NpcSpawnRule) (int32, int32, bool) {
	var m npcSpawnMap
	if s.maps != nil {
		m = s.maps
	}
	return FindNpcSpawnPoint(rule, s.world, m, 0, nil)
}

// add 把 NPC 放進世界並通知附近玩家。
func (s *BossSpawnSystem) add(npc *world.NpcInfo) {
	s.world.AddNpc(npc)
	if s.maps != nil {
		s.maps.SetImpassable(npc.MapID, npc.X, npc.Y, true)
	}
	for _, viewer := range s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID) {
		sendNpcPack(viewer.Session, npc)
	}
}
