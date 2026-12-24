package system

import (
	"fmt"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

const (
	dragonKeyItem     int32 = 47010 // 龍之鑰匙
	valleyPortalNpc   int32 = 81277 // 隱匿的巨龍谷入口
	firstLairMap      int16 = 1005  // 12 個副本依序使用 1005～1016
	lairsPerDragon          = 6
	lairMaxPlayers          = 32
	portalLifeTicks         = 2 * 60 * 60 * 5  // 龍之門扉存在 2 小時
	valleyLifeTicks         = 24 * 60 * 60 * 5 // 巨龍谷入口存在 24 小時
	lairReuseSeconds        = 300              // 副本關閉後多久可以重開
	bloodstainSeconds       = 3 * 24 * 60 * 60
	bloodstainRange   int32 = 50
	dragonSpread      int32 = 10
	actionAppear            = data.ActAxeWalk
)

// 龍之血痕的狀態編號。Java 的 4011、4012 在本專案是怪物技能，改用第三階段龍的編號。
const (
	bloodstainAntharas = handler.BloodstainAntharas
	bloodstainFafurion = handler.BloodstainFafurion
)

// dragonLine 是距離上一句幾秒後送出的訊息。
type dragonLine struct {
	wait int
	msg  uint16
}

// dragonLair 是一種龍的副本設定（Java: L1DragonSlayer）。
type dragonLair struct {
	name             string
	portalNpc        int32
	entryX, entryY   int32
	dragonX, dragonY int32
	x1, y1, x2, y2   int32 // 棲息地範圍，只有裡面的人收得到訊息
	dragons          [3]int32
	lines            [3][]dragonLine // 每一階段的龍出現前的對話，最後一句的 10 秒後出現
	lastWords        uint16
	victory          uint16
	bloodstain       int32
}

var dragonLairs = [...]dragonLair{
	{
		name: "安塔瑞斯", portalNpc: 81273, entryX: 32599, entryY: 32742, dragonX: 32783, dragonY: 32693,
		x1: 32740, y1: 32652, x2: 32827, y2: 32727,
		dragons: [3]int32{97006, 97007, 97008},
		lines: [3][]dragonLine{
			{{150, 1570}, {10, 1571}, {10, 1572}},
			{{0, 1573}, {10, 1574}, {10, 1575}, {30, 1576}},
			{{0, 1577}, {10, 1578}, {40, 1579}},
		},
		lastWords: 1580, victory: 1581, bloodstain: bloodstainAntharas,
	},
	{
		name: "法利昂", portalNpc: 81274, entryX: 32927, entryY: 32741, dragonX: 32955, dragonY: 32839,
		x1: 32921, y1: 32799, x2: 33009, y2: 32869,
		dragons: [3]int32{97044, 97045, 97046},
		lines: [3][]dragonLine{
			{{150, 1657}, {10, 1658}, {10, 1659}},
			{{0, 1661}, {10, 1662}, {10, 1663}, {30, 1664}},
			{{0, 1665}, {10, 1666}, {40, 1667}},
		},
		lastWords: 1668, victory: 1669, bloodstain: bloodstainFafurion,
	},
}

// lairGate 是副本內的傳送 NPC；enter 表示走進棲息地，第一個人進去後開始計時。
type lairGate struct {
	x, y    int32
	heading int16
	enter   bool
}

var lairGates = map[int32]lairGate{
	81301: {32795, 32665, 4, true},  // 安塔瑞斯棲息地入口
	81302: {32700, 32671, 6, false}, // 安塔瑞斯棲息地出口
	81303: {32988, 32843, 6, true},  // 法利昂棲息地入口
	81304: {32937, 32672, 6, false}, // 法利昂棲息地出口
	81306: {32677, 32746, 6, false}, // 回到安塔瑞斯洞穴入口
}

// dragonStep 是副本流程的一步：等待後送訊息並執行動作。
type dragonStep struct {
	dragonLine
	act func(*DragonSlayerSystem, *dragonRun)
}

// dragonRun 是一個進行中的副本。
type dragonRun struct {
	lair   *dragonLair
	slot   int
	portal *world.NpcInfo // nil 代表門扉已關閉
	life   int            // 門扉剩餘 tick
	steps  []dragonStep
	timer  int  // 距離下一步的 tick
	begun  bool // 有人進過棲息地
	sealed bool // 龍出現後不能再入場
	stage  int  // 已打倒幾個階段
	dragon *world.NpcInfo
}

func (r *dragonRun) mapID() int16 { return firstLairMap + int16(r.slot) }

func (r *dragonRun) play(steps ...dragonStep) {
	r.steps, r.timer = steps, steps[0].wait*5
}

// DragonSlayerSystem 是屠龍副本：用龍之鑰匙開門、打倒三個階段的龍、開啟隱匿的巨龍谷。
type DragonSlayerSystem struct {
	deps        *handler.Deps
	now         func() time.Time
	runs        [len(dragonLairs) * lairsPerDragon]*dragonRun // nil 代表可以開啟
	valley      *world.NpcInfo
	valleyTicks int
	store       dragonStore // nil 代表不保存進度
}

// NewDragonSlayerSystem 建立屠龍副本系統。
func NewDragonSlayerSystem(deps *handler.Deps) *DragonSlayerSystem {
	return &DragonSlayerSystem{deps: deps, now: time.Now}
}

// Phase implements coresys.System.
func (s *DragonSlayerSystem) Phase() coresys.Phase { return coresys.PhasePostUpdate }

// Update 推進所有副本與巨龍谷入口的計時。
func (s *DragonSlayerSystem) Update(time.Duration) {
	if s.valley != nil {
		if s.valleyTicks--; s.valleyTicks <= 0 {
			s.despawn(s.valley)
			s.valley = nil
			s.forget(valleySlot)
		}
	}
	for _, run := range s.runs {
		if run != nil {
			s.tick(run)
		}
	}
}

func (s *DragonSlayerSystem) tick(run *dragonRun) {
	if run.portal != nil {
		if run.life--; run.life <= 0 {
			s.closePortal(run)
			run.dragon, run.sealed = nil, true
			run.play(dragonStep{dragonLine{wait: 5}, (*DragonSlayerSystem).closeLair})
		}
	}
	if run.dragon != nil && (run.dragon.Dead || s.deps.World.GetNpc(run.dragon.ID) == nil) {
		s.dragonSlain(run)
	}
	if run.timer > 0 {
		run.timer--
	}
	for run.timer == 0 && len(run.steps) > 0 {
		step := run.steps[0]
		run.steps = run.steps[1:]
		if len(run.steps) > 0 {
			run.timer = run.steps[0].wait * 5
		}
		if step.msg != 0 {
			s.tell(run, step.msg)
		}
		if step.act != nil {
			step.act(s, run)
		}
	}
}

// FreeGates implements handler.DragonSlayerManager.
func (s *DragonSlayerSystem) FreeGates() (gates [4]bool) {
	for slot, run := range s.runs {
		if run == nil {
			gates[slot/lairsPerDragon] = true
		}
	}
	return gates
}

// OpenPortal implements handler.DragonSlayerManager.
func (s *DragonSlayerSystem) OpenPortal(sess *net.Session, player *world.PlayerInfo, gate int32) {
	if player.Dead || gate < 0 || int(gate) >= len(dragonLairs) {
		return
	}
	if hour := s.now().Hour(); hour >= 8 && hour < 12 {
		handler.SendServerMessage(sess, 1643) // 每日上午 8 點到 12 點為止，暫時無法使用龍之鑰匙
		return
	}
	first := int(gate) * lairsPerDragon
	slot := first
	for slot < first+lairsPerDragon && s.runs[slot] != nil {
		slot++
	}
	if slot == first+lairsPerDragon {
		return
	}
	key := player.Inv.FindByItemID(dragonKeyItem)
	if key == nil {
		handler.SendServerMessage(sess, 1567) // 需要龍之鑰匙
		return
	}
	lair := &dragonLairs[gate]
	x, y := player.X+npcHeadingDX[player.Heading&7], player.Y+npcHeadingDY[player.Heading&7]
	if s.deps.MapData != nil && !s.deps.MapData.IsPassablePoint(player.MapID, x, y) {
		x, y = player.X, player.Y
	}
	portal := s.spawn(lair.portalNpc, x, y, player.MapID, player.Heading)
	if portal == nil {
		return
	}
	s.deps.NpcSvc.ConsumeItem(sess, player, key.ObjectID, 1)
	// 龍門的進度馬上會存檔，鑰匙也要，否則當機後門還在、鑰匙卻回到背包
	if err := saveInventoriesNow(s.deps, player); err != nil {
		s.deps.Log.Error("開啟龍門後背包存檔失敗", zap.String("角色", player.Name), zap.Error(err))
	}
	s.runs[slot] = &dragonRun{lair: lair, slot: slot, portal: portal, life: portalLifeTicks}
	s.remember(int16(slot), 0, portal, portalLifeTicks)
	s.deps.Log.Info(fmt.Sprintf("開啟龍之門扉  角色=%s  副本=%s  編號=%d", player.Name, lair.name, slot))
}

// Talk implements handler.DragonSlayerManager.
func (s *DragonSlayerSystem) Talk(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo) {
	if player.Dead || player.MapID != npc.MapID || player.ShowID != npc.ShowID ||
		chebyshev32(player.X, player.Y, npc.X, npc.Y) > 20 {
		return
	}
	if npc.NpcID == valleyPortalNpc {
		html := "dsecret3"
		switch {
		case player.Level >= 52:
			html = "dsecret2"
		case player.Level >= 30:
			html = "dsecret1"
		}
		handler.SendHypertext(sess, npc.ID, html)
		return
	}
	if gate, ok := lairGates[npc.NpcID]; ok {
		if run := s.runAt(player.MapID); gate.enter && run != nil && !run.begun {
			run.begun = true
			s.playStage(run)
		}
		handler.TeleportPlayer(sess, player, gate.x, gate.y, player.MapID, gate.heading, s.deps)
		return
	}
	for _, run := range s.runs {
		if run != nil && run.portal == npc {
			s.enter(sess, player, run)
			return
		}
	}
}

func (s *DragonSlayerSystem) enter(sess *net.Session, player *world.PlayerInfo, run *dragonRun) {
	switch {
	case len(s.players(run.mapID())) >= lairMaxPlayers:
		handler.SendServerMessage(sess, 1536) // 參與人員已額滿，目前無法再入場
	case run.sealed:
		handler.SendServerMessage(sess, 1537) // 攻略已經開始，目前無法入場
	case player.HasBuff(run.lair.bloodstain):
		handler.SendServerMessage(sess, 1626) // 血痕的氣味消失之前，無法再進入龍之門扉
	default:
		handler.TeleportPlayer(sess, player, run.lair.entryX, run.lair.entryY, run.mapID(), 2, s.deps)
	}
}

func (s *DragonSlayerSystem) runAt(mapID int16) *dragonRun {
	if slot := int(mapID - firstLairMap); slot >= 0 && slot < len(s.runs) {
		return s.runs[slot]
	}
	return nil
}

func (s *DragonSlayerSystem) players(mapID int16) []*world.PlayerInfo {
	var found []*world.PlayerInfo
	s.deps.World.AllPlayers(func(p *world.PlayerInfo) {
		if p.MapID == mapID {
			found = append(found, p)
		}
	})
	return found
}

// tell 送訊息給棲息地裡的人。
func (s *DragonSlayerSystem) tell(run *dragonRun, msg uint16) {
	l := run.lair
	for _, p := range s.players(run.mapID()) {
		if p.X >= l.x1 && p.X <= l.x2 && p.Y >= l.y1 && p.Y <= l.y2 {
			handler.SendServerMessage(p.Session, msg)
		}
	}
}

// playStage 播放目前階段的對話，最後放出龍。
func (s *DragonSlayerSystem) playStage(run *dragonRun) {
	var steps []dragonStep
	for _, line := range run.lair.lines[run.stage] {
		steps = append(steps, dragonStep{dragonLine: line})
	}
	run.play(append(steps, dragonStep{dragonLine{wait: 10}, (*DragonSlayerSystem).releaseDragon})...)
}

func (s *DragonSlayerSystem) releaseDragon(run *dragonRun) {
	run.sealed = true
	l := run.lair
	x, y := l.dragonX, l.dragonY
	for range 50 {
		tx := l.dragonX + int32(world.RandInt(int(dragonSpread))-world.RandInt(int(dragonSpread)))
		ty := l.dragonY + int32(world.RandInt(int(dragonSpread))-world.RandInt(int(dragonSpread)))
		if s.deps.MapData == nil || s.deps.MapData.IsPassablePoint(run.mapID(), tx, ty) {
			x, y = tx, ty
			break
		}
	}
	run.dragon = s.spawn(l.dragons[run.stage], x, y, run.mapID(), int16(world.RandInt(8)))
	if run.dragon != nil && s.deps.SprTable != nil {
		setNpcMagicCooldown(run.dragon, s.deps.SprTable.GetSprSpeed(int(run.dragon.GfxID), actionAppear))
	}
}

// dragonSlain 進入下一階段；打倒最後一階段就給附近的人血痕並結束副本。
func (s *DragonSlayerSystem) dragonSlain(run *dragonRun) {
	dragon := run.dragon
	run.dragon = nil
	if run.stage++; run.stage < len(run.lair.dragons) {
		s.remember(int16(run.slot), run.stage, run.portal, run.life)
		s.playStage(run)
		return
	}
	s.forget(int16(run.slot))
	for _, p := range s.deps.World.GetNearbyPlayersInShowRange(dragon.X, dragon.Y, dragon.MapID, 0, dragon.ShowID, bloodstainRange) {
		handler.SendServerMessage(p.Session, run.lair.lastWords)
		applyBless(s.deps, p, run.lair.bloodstain, bloodstainSeconds)
	}
	run.play(dragonStep{dragonLine{10, run.lair.victory}, (*DragonSlayerSystem).finish})
	s.deps.Log.Info(fmt.Sprintf("屠龍副本完成  副本=%s  編號=%d", run.lair.name, run.slot))
}

// finish 開啟巨龍谷入口後關閉副本；入口已經存在時直接關閉。
func (s *DragonSlayerSystem) finish(run *dragonRun) {
	leave := dragonStep{dragonLine{wait: 5}, (*DragonSlayerSystem).closeLair}
	if s.valley != nil {
		run.play(leave)
		return
	}
	run.play(
		dragonStep{dragonLine{10, 1582}, (*DragonSlayerSystem).openValley}, // 威頓村莊出現了通往隱匿的巨龍谷入口
		dragonStep{dragonLine: dragonLine{5, 1583}},
		dragonStep{dragonLine: dragonLine{5, 1584}}, // 快離開這裡吧，門就快要關了
		leave,
	)
}

func (s *DragonSlayerSystem) openValley(*dragonRun) {
	if s.valley == nil {
		s.valley, s.valleyTicks = s.spawn(valleyPortalNpc, 33726, 32506, 4, 0), valleyLifeTicks
		s.remember(valleySlot, 0, s.valley, s.valleyTicks)
	}
}

func (s *DragonSlayerSystem) closePortal(run *dragonRun) {
	if run.portal != nil {
		s.despawn(run.portal)
		run.portal = nil
	}
}

// closeLair 關門、送走所有人並清空副本，過一陣子才能重新開啟（Java: resetDragonSlayer）。
func (s *DragonSlayerSystem) closeLair(run *dragonRun) {
	s.closePortal(run)
	s.forget(int16(run.slot))
	mapID := run.mapID()
	for _, p := range s.players(mapID) {
		if p.Dead {
			s.deps.Death.ProcessRestart(p.Session, p)
			continue
		}
		handler.TeleportPlayer(p.Session, p, 33710, 32521, 4, p.Heading, s.deps) // 威頓村
	}
	for _, npc := range s.deps.World.NpcList() {
		if npc.MapID == mapID && npc.Impl == "L1Monster" {
			hideNpc(s.deps, npc)
			s.deps.World.RemoveNpc(npc.ID)
		}
	}
	s.deps.World.ClearGroundItems(mapID)
	for _, door := range s.deps.World.GetDoorsByMap(mapID) {
		if door.Close() {
			handler.BroadcastDoorClose(door, s.deps)
		}
	}
	run.play(dragonStep{dragonLine{wait: lairReuseSeconds}, func(s *DragonSlayerSystem, run *dragonRun) {
		s.runs[run.slot] = nil
	}})
}

// spawn 放出 NPC 並播放出場動作。
func (s *DragonSlayerSystem) spawn(npcID, x, y int32, mapID, heading int16) *world.NpcInfo {
	npc := newRuntimeNpcFromTemplate(s.deps.Npcs.Get(npcID), x, y, mapID, heading, 0, 0, s.deps.SprTable)
	if npc == nil {
		return nil
	}
	s.deps.World.AddNpc(npc)
	if s.deps.MapData != nil {
		s.deps.MapData.SetImpassable(mapID, x, y, true)
	}
	for _, viewer := range s.deps.World.GetNearbyPlayersInShow(x, y, mapID, 0, npc.ShowID) {
		sendNpcPack(viewer.Session, npc)
		handler.SendActionGfx(viewer.Session, npc.ID, actionAppear)
	}
	return npc
}

// despawn 播放消失動作後移除 NPC。
func (s *DragonSlayerSystem) despawn(npc *world.NpcInfo) {
	viewers := s.deps.World.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	handler.BroadcastToPlayers(viewers, handler.BuildActionGfx(npc.ID, actionDie))
	hideNpc(s.deps, npc)
	handler.BroadcastToPlayers(viewers, handler.BuildRemoveObject(npc.ID))
	s.deps.World.RemoveNpc(npc.ID)
}

var _ handler.DragonSlayerManager = (*DragonSlayerSystem)(nil)
