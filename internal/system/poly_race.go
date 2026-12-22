package system

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 寵物競速（Java: L1PolyRace）：玩家變身成動物賽跑，先跑完 4 圈的人獲勝。
const (
	polyRaceMapID    = handler.PolyRaceMapID
	polyRaceLaps     = 4
	polyRaceMax      = 10
	polyRaceMin      = 2
	polyRaceFee      = 1000
	polyRacePrize    = 41308 // 勇者的南瓜袋子
	polyRaceMinAge   = 30    // 最低等級
	polyRaceAskEnter = 1256  // 要進入到競賽場地嗎？

	skillStatusBrave2 int32 = 1026 // 超級加速

	// 各階段長度（ticks）
	polyRaceWait      = 60 * 5
	polyRaceCheck     = 30 * 5
	polyRaceCountdown = 5 * 5
	polyRaceLimit     = 240 * 5
	polyRaceLeave     = 5 * 5
	polyRaceCompare   = 2 * 5
	polyRaceTrapDelay = 4 * 5
)

type polyRaceState int

const (
	polyRaceIdle    polyRaceState = iota // 等人報名
	polyRaceEnter                        // 進場
	polyRaceGather                       // 即將開始，再等 30 秒
	polyRaceReady                        // 倒數 5 秒
	polyRaceRunning                      // 比賽中
	polyRaceOver                         // 等待傳送回村
)

// polyRaceForms 是隨機變成的動物。
var polyRaceForms = []int32{
	936, 3134, 1642, 931, 96, 4038, 938, 929, 1540, 3783, 2145, 934, 3918, 3199, 3184, 3132,
	3107, 3188, 3211, 3143, 3182, 3156, 3154, 3178, 4133, 5089, 945, 4171, 2541, 2001, 1649, 29,
}

// raceZone 是賽道上的長方形區域。
type raceZone struct{ x1, y1, x2, y2 int32 }

func (z raceZone) contains(x, y int32) bool { return x >= z.x1 && x <= z.x2 && y >= z.y1 && y <= z.y2 }

const (
	raceLow  int32 = 0
	raceHigh int32 = 1 << 30
)

// polyRaceCheckpoints 要依序通過才算跑完一圈，最後一個是終點線。
var polyRaceCheckpoints = []raceZone{
	{32762, 32845, 32762, raceHigh}, {32754, 32845, 32754, raceHigh}, {32748, 32845, 32748, raceHigh},
	{raceLow, 32844, 32743, 32844}, {raceLow, 32840, 32742, 32840}, {raceLow, 32835, 32742, 32835},
	{raceLow, 32830, 32742, 32830}, {raceLow, 32826, 32742, 32826}, {raceLow, 32822, 32742, 32822},
	{32749, raceLow, 32749, 32818}, {32755, raceLow, 32755, 32818}, {32760, raceLow, 32760, 32818},
	{32765, raceLow, 32765, 32818}, {32770, raceLow, 32770, 32818}, {32775, raceLow, 32775, 32818},
	{32780, raceLow, 32780, 32818}, {32785, raceLow, 32785, 32818}, {32789, raceLow, 32789, 32818},
	{32792, 32821, raceHigh, 32821}, {32793, 32826, raceHigh, 32826}, {32793, 32831, raceHigh, 32831},
	{32793, 32836, raceHigh, 32836}, {32793, 32842, raceHigh, 32842},
	{32790, 32845, 32790, raceHigh}, {32785, 32845, 32785, raceHigh}, {32780, 32845, 32780, raceHigh},
	{32775, 32845, 32775, raceHigh}, {32770, 32845, 32770, raceHigh}, {32764, 32845, 32764, raceHigh},
}

// polyRaceTrap 是地上的機關；特效顯示在 x, y。
type polyRaceTrap struct {
	raceZone
	x, y int32
	poly bool // true 變身，false 加速
}

var polyRaceTraps = []polyRaceTrap{
	{raceZone{32748, 32845, 32748, 32846}, 32748, 32845, false},
	{raceZone{32748, 32847, 32748, 32848}, 32748, 32847, false},
	{raceZone{32748, 32849, 32748, 32850}, 32748, 32849, false},
	{raceZone{32748, 32851, 32748, 32851}, 32748, 32851, false},
	{raceZone{32762, 32811, 32762, 32812}, 32762, 32811, false},
	{raceZone{32799, 32830, 32800, 32830}, 32800, 32830, false},
	{raceZone{32736, 32840, 32737, 32840}, 32737, 32840, true},
	{raceZone{32738, 32840, 32739, 32840}, 32739, 32840, true},
	{raceZone{32740, 32840, 32741, 32840}, 32741, 32840, true},
	{raceZone{32749, 32817, 32749, 32818}, 32749, 32817, true},
	{raceZone{32749, 32815, 32749, 32816}, 32749, 32815, true},
	{raceZone{32749, 32813, 32749, 32814}, 32749, 32813, true},
	{raceZone{32749, 32811, 32749, 32812}, 32749, 32811, true},
	{raceZone{32790, 32812, 32790, 32813}, 32790, 32812, true},
	{raceZone{32793, 32831, 32794, 32831}, 32794, 32831, true},
}

// polyRacer 是一位參賽者。
type polyRacer struct {
	player    *world.PlayerInfo
	lap       int // 從 1 開始
	check     int // 下一個要通過的檢查點
	polyWait  int // 機關的冷卻
	speedWait int
}

func (r *polyRacer) score() int { return r.lap*len(polyRaceCheckpoints) + r.check }

// PolyRaceSystem 寵物競速。Phase 3 (PostUpdate)。
type PolyRaceSystem struct {
	world   *world.State
	deps    *handler.Deps
	state   polyRaceState
	ticks   int                 // 目前階段經過的 ticks
	orders  []*world.PlayerInfo // 預約進場的玩家
	racers  []*polyRacer
	ranking []*polyRacer // 上次公布的名次
	winner  *polyRacer
}

func NewPolyRaceSystem(ws *world.State, deps *handler.Deps) *PolyRaceSystem {
	return &PolyRaceSystem{world: ws, deps: deps}
}

func (s *PolyRaceSystem) Phase() coresys.Phase { return coresys.PhasePostUpdate }

func (s *PolyRaceSystem) Update(_ time.Duration) {
	if s.state == polyRaceIdle {
		return
	}
	s.ticks++
	// 中途離開賽場的玩家不再參賽
	s.racers = slices.DeleteFunc(s.racers, func(r *polyRacer) bool { return r.player.MapID != polyRaceMapID })

	switch s.state {
	case polyRaceEnter:
		if s.ticks >= polyRaceWait {
			s.each(func(r *polyRacer) { handler.SendServerMessage(r.player.Session, 1258) })
			s.enter(polyRaceGather)
		}
	case polyRaceGather:
		if s.ticks < polyRaceCheck {
			return
		}
		s.orders = nil
		if len(s.racers) < polyRaceMin {
			s.cancel()
			return
		}
		s.start()
	case polyRaceReady:
		if s.ticks >= polyRaceCountdown {
			s.broadcast(buildRace(raceCountDown))
			s.setDoors(true)
			s.enter(polyRaceRunning)
		}
	case polyRaceRunning:
		for _, r := range s.racers {
			r.polyWait--
			r.speedWait--
		}
		if s.ticks%polyRaceCompare == 0 {
			s.compare()
		}
		if s.ticks >= polyRaceLimit {
			s.broadcast(buildRace(raceGameOver))
			s.enter(polyRaceOver)
		}
	case polyRaceOver:
		if s.ticks >= polyRaceLeave {
			s.finish()
		}
	}
}

func (s *PolyRaceSystem) enter(state polyRaceState) { s.state, s.ticks = state, 0 }

func (s *PolyRaceSystem) each(fn func(*polyRacer)) {
	for _, r := range s.racers {
		fn(r)
	}
}

func (s *PolyRaceSystem) broadcast(data []byte) {
	s.each(func(r *polyRacer) { r.player.Session.Send(data) })
}

// Join implements handler.PolyRaceManager — 報名。先確認可以參加才收費（Java 先收費，額滿時不退）。
func (s *PolyRaceSystem) Join(sess *net.Session, player *world.PlayerInfo) {
	switch {
	case player.Level < polyRaceMinAge:
		handler.SendServerMessageArgs(sess, 1273, strconv.Itoa(polyRaceMinAge), "99")
		return
	case s.state >= polyRaceReady:
		handler.SendServerMessage(sess, 1182) // 遊戲已經開始了
		return
	case slices.Contains(s.orders, player):
		handler.SendServerMessage(sess, 1254) // 已經預約過了
		return
	case len(s.racers)+len(s.orders) >= polyRaceMax:
		handler.SendSystemMessage(sess, "遊戲人數已達上限")
		return
	case countHeld(player.Inv, world.AdenaItemID) < polyRaceFee:
		handler.SendServerMessage(sess, 189) // 金幣不足
		return
	}
	consumeUnequipped(sess, player, world.AdenaItemID, polyRaceFee)
	if s.state != polyRaceIdle {
		s.admit(player)
		return
	}
	s.orders = append(s.orders, player)
	handler.SendServerMessageStr(sess, 1253, strconv.Itoa(len(s.orders))) // 已預約到第 %0 順位
	if len(s.orders) >= polyRaceMin {
		for _, p := range s.orders {
			p.PendingYesNoType = polyRaceAskEnter
			handler.SendYesNoDialog(p.Session, polyRaceAskEnter)
		}
		s.enter(polyRaceEnter)
	}
}

// Answer implements handler.PolyRaceManager — 回應進場確認。
func (s *PolyRaceSystem) Answer(player *world.PlayerInfo, accepted bool) {
	i := slices.Index(s.orders, player)
	if i < 0 {
		return
	}
	s.orders = slices.Delete(s.orders, i, i+1)
	if !accepted || player.Dead {
		handler.SendServerMessage(player.Session, 1255) // 取消進場
		return
	}
	s.admit(player)
}

// admit 把玩家送進賽場。
func (s *PolyRaceSystem) admit(player *world.PlayerInfo) {
	s.deps.Skill.CancelAllBuffs(player)
	handler.TeleportPlayer(player.Session, player, 32768, 32849, polyRaceMapID, 6, s.deps)
	s.racers = append(s.racers, &polyRacer{player: player, lap: 1})
}

// Leave implements handler.PolyRaceManager — 玩家離線時退出比賽與預約。
func (s *PolyRaceSystem) Leave(player *world.PlayerInfo) {
	s.orders = slices.DeleteFunc(s.orders, func(p *world.PlayerInfo) bool { return p == player })
	s.racers = slices.DeleteFunc(s.racers, func(r *polyRacer) bool { return r.player == player })
}

// Moved implements handler.PolyRaceManager — 每走一步檢查機關與檢查點。
func (s *PolyRaceSystem) Moved(player *world.PlayerInfo) {
	if s.state != polyRaceRunning {
		return
	}
	i := slices.IndexFunc(s.racers, func(r *polyRacer) bool { return r.player == player })
	if i < 0 {
		return
	}
	r := s.racers[i]
	for _, trap := range polyRaceTraps {
		if !trap.contains(player.X, player.Y) {
			continue
		}
		if trap.poly {
			s.randomPoly(r, trap.x, trap.y)
		} else {
			s.speedUp(r, trap.x, trap.y)
		}
		break
	}
	if !polyRaceCheckpoints[r.check].contains(player.X, player.Y) {
		return
	}
	if r.check++; r.check < len(polyRaceCheckpoints) {
		return
	}
	if r.lap == polyRaceLaps {
		s.win(r)
		return
	}
	r.lap, r.check = r.lap+1, 0
	player.Session.Send(buildRaceLap(r.lap))
}

func (s *PolyRaceSystem) win(r *polyRacer) {
	s.winner = r
	result := buildRaceWinner(r.player.Name, s.ticks/5)
	s.each(func(o *polyRacer) {
		handler.SendServerMessage(o.player.Session, 1259) // 稍後將往村莊移動
		o.player.Session.Send(result)
	})
	s.enter(polyRaceOver)
}

func (s *PolyRaceSystem) start() {
	names := s.names()
	for i, r := range s.racers {
		s.speedUp(r, 0, 0)
		s.randomPoly(r, 0, 0)
		sess := r.player.Session
		handler.SendServerMessage(sess, 1257) // 比賽即將開始
		sess.Send(buildRace(raceGameStart))
		sess.Send(buildRaceLap(r.lap))
		sess.Send(buildRacePlayers(names, i))
	}
	s.enter(polyRaceReady)
}

// cancel 人數不足，退還報名費。
func (s *PolyRaceSystem) cancel() {
	s.each(func(r *polyRacer) {
		handler.SendServerMessage(r.player.Session, 1264)
		s.deps.ItemCreate.GiveItem(r.player.Session, r.player, world.AdenaItemID, polyRaceFee)
	})
	s.enter(polyRaceOver)
}

// finish 頒獎、把所有人送回村莊並準備下一場。
func (s *PolyRaceSystem) finish() {
	if w := s.winner; w != nil && slices.Contains(s.racers, w) {
		if item, ok := s.deps.ItemCreate.GiveItem(w.player.Session, w.player, polyRacePrize, 1); ok {
			handler.SendServerMessageStr(w.player.Session, 403, item.Name)
		}
	}
	for _, r := range s.racers {
		r.player.Session.Send(buildRace(raceGameEnd))
		s.deps.Skill.CancelAllBuffs(r.player)
		if r.player.TempCharGfx != 0 {
			s.deps.Polymorph.UndoPoly(r.player)
		}
		handler.TeleportPlayer(r.player.Session, r.player, 32616, 32782, 4, 5, s.deps)
	}
	s.setDoors(false)
	s.racers, s.ranking, s.winner = nil, nil, nil
	s.enter(polyRaceIdle)
}

func (s *PolyRaceSystem) setDoors(open bool) {
	for _, door := range s.world.GetDoorsByMap(polyRaceMapID) {
		if open && door.Open() {
			handler.BroadcastDoorOpen(door, s.deps)
		}
		if !open && door.Close() {
			handler.BroadcastDoorClose(door, s.deps)
		}
	}
}

// compare 名次有變動時重新公布。
func (s *PolyRaceSystem) compare() {
	ranking := slices.Clone(s.racers)
	slices.SortStableFunc(ranking, func(a, b *polyRacer) int { return cmp.Compare(b.score(), a.score()) })
	if slices.Equal(ranking, s.ranking) {
		return
	}
	s.ranking = ranking
	names := make([]string, len(ranking))
	for i, r := range ranking {
		names[i] = r.player.Name
	}
	for i, r := range ranking {
		r.player.Session.Send(buildRacePlayers(names, i))
	}
}

func (s *PolyRaceSystem) names() []string {
	names := make([]string, len(s.racers))
	for i, r := range s.racers {
		names[i] = r.player.Name
	}
	return names
}

func (s *PolyRaceSystem) randomPoly(r *polyRacer, x, y int32) {
	if r.polyWait > 0 {
		return
	}
	r.polyWait = polyRaceTrapDelay
	s.deps.Polymorph.DoPoly(r.player, polyRaceForms[world.RandInt(len(polyRaceForms))], 3600, data.PolyCauseNPC)
	s.broadcast(buildEffectLocation(x, y, 6675))
}

// speedUp 競速專用的超級加速 15 秒，加上一般加速 150 秒。
func (s *PolyRaceSystem) speedUp(r *polyRacer, x, y int32) {
	if r.speedWait > 0 {
		return
	}
	r.speedWait = polyRaceTrapDelay
	p := r.player
	for _, id := range []int32{skillStatusBrave2, handler.SkillStatusHaste} {
		handler.RemoveBuffAndRevert(p, id, s.deps)
	}
	p.AddBuff(&world.ActiveBuff{SkillID: skillStatusBrave2, TicksLeft: 15 * 5, SetBraveSpeed: 5})
	p.AddBuff(&world.ActiveBuff{SkillID: handler.SkillStatusHaste, TicksLeft: 150 * 5, SetMoveSpeed: 1})
	p.BraveSpeed, p.BraveTicks = 5, 15*5
	p.MoveSpeed, p.HasteTicks = 1, 150*5
	for _, viewer := range s.world.GetNearbyPlayersInShow(p.X, p.Y, p.MapID, 0, p.ShowID) {
		sendBravePacket(viewer.Session, p.CharID, 5, 15)
		sendSpeedPacket(viewer.Session, p.CharID, 1, 150)
	}
	s.broadcast(buildEffectLocation(x, y, 6674))
}

// 競賽視窗封包（Java: S_Race）。
const (
	raceGameStart  = 0x40
	raceCountDown  = 0x41
	racePlayerInfo = 0x42
	raceLap        = 0x43
	raceWinner     = 0x44
	raceGameOver   = 0x45
	raceGameEnd    = 0x46
)

func buildRace(kind byte) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(kind)
	if kind == raceGameStart {
		w.WriteC(5) // 倒數秒數
	}
	return w.Bytes()
}

// buildRacePlayers 依名次列出參賽者；rank 是收到封包的玩家的名次，從 0 開始。
func buildRacePlayers(names []string, rank int) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(racePlayerInfo)
	w.WriteH(uint16(len(names)))
	w.WriteH(uint16(rank))
	for _, name := range names {
		w.WriteS(name)
	}
	return w.Bytes()
}

func buildRaceLap(lap int) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(raceLap)
	w.WriteH(polyRaceLaps)
	w.WriteH(uint16(lap))
	return w.Bytes()
}

func buildRaceWinner(name string, seconds int) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(raceWinner)
	w.WriteS(name)
	w.WriteD(int32(seconds) * 1000)
	return w.Bytes()
}
