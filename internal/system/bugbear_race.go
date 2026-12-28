package system

import (
	"cmp"
	"context"
	"fmt"
	"math/rand/v2"
	"strconv"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 食人妖精賽跑（Java: L1BugBearRace）。奇岩賽場每場 5 隻選手，開賽前約 9 分鐘販售彩券，
// 衝線第一的選手派彩：本場彩券總額扣一成後，由押中的彩券平分。
const (
	raceFirstRunnerNpc  int32 = 91350 // 食人妖精寶寶 91350–91369
	raceRunnerTemplates       = 20
	raceRunnerCount           = 5
	raceMapID           int16 = 4
	raceTicketPrice     int32 = 500

	raceWaitSeconds  = 60               // 上一場結束到開始售票
	raceReadySeconds = 9*60 - 10        // 售票時間（Java READY_TIME）
	raceEndSeconds   = 30               // 全部衝線後到下一輪
	raceMaxRunTime   = 10 * time.Minute // 選手卡住時強制結束（Java 沒有）

	raceManagerCecile int32 = 70035 // 賽西：宣布優勝
	raceManagerParkin int32 = 70041 // 波金
	raceManagerPory   int32 = 70042 // 波麗
)

type raceStatus int

const (
	raceNone raceStatus = iota
	raceReady
	racePlaying
	raceEnd
)

// raceSegmentHeading 每一段賽道的前進方向（Java checkPosition defaultHead）。
var raceSegmentHeading = [6]int16{6, 7, 0, 1, 2, 2}

// RaceStore 場次紀錄的存取。
type RaceStore interface {
	LoadAll(ctx context.Context) ([]persist.RaceRound, error)
	Start(ctx context.Context, round int32) error
	Finish(ctx context.Context, round int32, winner int16, payout int32) error
}

type raceRunner struct {
	npc       *world.NpcInfo
	nameID    string // 樣板的 nameid（狀態頁、廣播用）
	number    int32  // 選手編號 1–20
	segment   int    // Java _runnerStatus
	condition int    // -1 不佳、0 普通、1 良好
	winRate   float64
	bets      int32
	payout    int32 // 押中時每張彩券的派彩
	brave     bool
	interval  time.Duration
	moveAcc   time.Duration
	done      bool // 已跑完全程
}

// raceResult 已決定的場次：finished=false 表示作廢（伺服器重啟、選手卡住），彩券以原價收回。
type raceResult struct {
	winner   int32
	payout   int32
	finished bool
}

// BugBearRaceSystem 食人妖精賽跑。Phase 2 (Update)。
type BugBearRaceSystem struct {
	world *world.State
	maps  *data.MapDataTable
	deps  *handler.Deps
	store RaceStore
	rng   *rand.Rand

	status   raceStatus
	elapsed  time.Duration // 目前階段經過的時間
	second   int           // 目前階段下一個要處理的整秒
	round    int32
	runners  []*raceRunner
	offers   []*data.ShopItem
	totalBet int64
	winner   *raceRunner
	results  map[int32]raceResult
}

func NewBugBearRaceSystem(ws *world.State, maps *data.MapDataTable, deps *handler.Deps, store RaceStore) *BugBearRaceSystem {
	return &BugBearRaceSystem{
		world:   ws,
		maps:    maps,
		deps:    deps,
		store:   store,
		rng:     rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())),
		results: make(map[int32]raceResult),
	}
}

// Load 載入過去的場次。上次停機時沒跑完的場次作廢。
func (s *BugBearRaceSystem) Load(ctx context.Context) error {
	rounds, err := s.store.LoadAll(ctx)
	if err != nil {
		return err
	}
	for _, r := range rounds {
		s.round = max(s.round, r.Round)
		s.results[r.Round] = raceResult{winner: int32(r.Winner), payout: r.Payout, finished: r.Finished}
	}
	return nil
}

func (s *BugBearRaceSystem) Phase() coresys.Phase { return coresys.PhaseUpdate }

func (s *BugBearRaceSystem) Update(dt time.Duration) {
	s.elapsed += dt
	for s.status != racePlaying && time.Duration(s.second)*time.Second <= s.elapsed {
		sec := s.second
		s.second++
		if s.onSecond(sec) {
			return // 換了階段
		}
	}
	if s.status == racePlaying {
		for time.Duration(s.second)*time.Second <= s.elapsed {
			sec := s.second
			s.second++
			s.onPlayingSecond(sec)
		}
		if s.status == racePlaying {
			s.moveRunners(dt)
		}
		if s.status == racePlaying && s.elapsed >= raceMaxRunTime {
			s.deps.Log.Warn("食人妖精賽跑逾時，本場作廢", zap.Int32("場次", s.round))
			s.endRace()
		}
	}
}

func (s *BugBearRaceSystem) enter(status raceStatus) {
	s.status = status
	s.elapsed = 0
	s.second = 0
}

// onSecond 處理非比賽中各階段的整秒事件，回傳 true 表示換了階段。
func (s *BugBearRaceSystem) onSecond(sec int) bool {
	switch s.status {
	case raceNone:
		if sec == 0 {
			s.announce("$376 10 $377")
		}
		if sec >= raceWaitSeconds {
			s.startReady()
			return true
		}
	case raceReady:
		switch {
		case sec < raceReadySeconds-1:
			if sec%60 == 0 {
				s.announce(fmt.Sprintf("$376 %d $377", 1+(raceReadySeconds-sec)/60))
			}
		case sec == raceReadySeconds-1:
			s.announce("$363") // 預備！
		case sec < raceReadySeconds+10:
			s.announce(strconv.Itoa(raceReadySeconds + 10 - sec))
		default:
			s.announce("$364") // 開始！
			s.startPlaying()
			return true
		}
	case raceEnd:
		if sec >= raceEndSeconds {
			s.enter(raceNone)
			return true
		}
	}
	return false
}

// startReady 換上新選手、開始販售彩券。
func (s *BugBearRaceSystem) startReady() {
	s.clearRunners()
	s.round++
	s.persist(func(ctx context.Context) error { return s.store.Start(ctx, s.round) })
	s.spawnRunners()
	s.offers = make([]*data.ShopItem, 0, len(s.runners))
	for i, r := range s.runners {
		s.offers = append(s.offers, &data.ShopItem{
			ItemID:          data.RaceTicketID(s.round, r.number),
			Order:           int32(i),
			SellingPrice:    raceTicketPrice,
			PackCount:       1,
			PurchasingPrice: -1,
		})
	}
	s.enter(raceReady)
}

func (s *BugBearRaceSystem) spawnRunners() {
	numbers := s.rng.Perm(raceRunnerTemplates)[:raceRunnerCount]
	for i, n := range numbers {
		tmpl := s.deps.Npcs.Get(raceFirstRunnerNpc + int32(n))
		if tmpl == nil {
			continue
		}
		x, y := int32(33522-i*2), int32(32861+i*2)
		npc := world.NewNpc(tmpl, x, y, raceMapID, raceSegmentHeading[0], s.deps.SprTable)
		npc.NameID = fmt.Sprintf("#%d %s", n+1, tmpl.NameID)
		interval := 2 * time.Duration(cmp.Or(npc.MoveSpeed, 320)) * time.Millisecond // Java spawnOne 移動速度 ×2
		npc.MoveSpeed = 0                                                            // 不交給一般 NPC AI 隨機走動
		s.world.AddNpc(npc)
		for _, viewer := range s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID) {
			sendNpcPack(viewer.Session, npc)
		}
		s.runners = append(s.runners, &raceRunner{
			npc:       npc,
			nameID:    tmpl.NameID,
			number:    int32(n + 1),
			condition: s.rng.IntN(3) - 1,
			winRate:   s.randomRate(),
			interval:  interval,
		})
	}
}

// randomRate 0.01–100.00（Java getRandomProbability）。
func (s *BugBearRaceSystem) randomRate() float64 {
	return float64(s.rng.IntN(10000)+1) / 100
}

// startPlaying 停止售票、開門起跑、公布派彩倍率。
func (s *BugBearRaceSystem) startPlaying() {
	s.offers = nil
	s.setDoors(true)
	pool := s.totalBet * 9 / 10 // 一成歸管理員
	for _, r := range s.runners {
		if r.bets > 0 {
			r.payout = int32(min(pool/int64(r.bets), int64(1<<31-1)))
		}
	}
	s.enter(racePlaying)
}

func (s *BugBearRaceSystem) onPlayingSecond(sec int) {
	if sec == 0 {
		return
	}
	// 每秒重新判定是否加速（Java StartBuffTimer）
	for _, r := range s.runners {
		r.brave = s.randomRate() <= r.winRate*(1+0.2*float64(r.condition))
	}
	// 起跑後逐一公布派彩倍率
	if sec <= len(s.runners) {
		r := s.runners[sec-1]
		odds := float64(r.payout) / float64(raceTicketPrice)
		s.announce(r.nameID + " $402 " + strconv.FormatFloat(odds, 'f', -1, 64))
	}
}

func (s *BugBearRaceSystem) moveRunners(dt time.Duration) {
	for _, r := range s.runners {
		if r.done {
			continue
		}
		r.moveAcc += dt
		interval := r.interval
		if r.brave {
			interval -= interval / 4
		}
		for r.moveAcc >= interval && !r.done && s.status == racePlaying {
			r.moveAcc -= interval
			s.step(r)
		}
	}
}

// step 選手前進一格（Java BugBearRunning.run 迴圈的一次）。
func (s *BugBearRaceSystem) step(r *raceRunner) {
	npc := r.npc
	h := npc.Heading
	if s.maps != nil {
		for range 8 {
			if s.maps.IsPassableIgnoreOccupant(npc.MapID, npc.X, npc.Y, int(h)) {
				break
			}
			if s.maps.IsPassableIgnoreOccupant(npc.MapID, npc.X, npc.Y, int((h+1)&7)) {
				h = (h + 1) & 7
				break
			}
			h = (h + 7) & 7
		}
	}
	oldX, oldY := npc.X, npc.Y
	s.world.UpdateNpcPosition(npc.ID, npc.X+npcHeadingDX[h], npc.Y+npcHeadingDY[h], h)
	nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
	handler.BroadcastToPlayers(nearby, buildNpcMove(npc.ID, oldX, oldY, h))
	s.checkPosition(r)
}

// checkPosition 依座標推進賽段並轉向（Java checkPosition）。
func (s *BugBearRaceSystem) checkPosition(r *raceRunner) {
	x, y := r.npc.X, r.npc.Y
	reached := false
	switch r.segment {
	case 0:
		reached = x >= 33476 && x <= 33484 && y >= 32861 && y <= 32869
	case 1:
		reached = x >= 33464 && x <= 33473 && y == 32858
	case 2:
		reached = x >= 33464 && x <= 33473 && y == 32852
	case 3:
		reached = x == 33478 && y >= 32838 && y <= 32847
	case 4:
		reached = x == 33523 && y >= 32838 && y <= 32847
	case 5:
		reached = x == 33527 && y >= 32839 && y <= 32847
	}
	r.npc.Heading = raceSegmentHeading[r.segment]
	if !reached {
		return
	}
	if r.segment < 5 {
		r.segment++
		r.npc.Heading = raceSegmentHeading[r.segment]
		if r.segment == 5 && s.winner == nil {
			s.goal(r)
		}
		return
	}
	r.done = true // 跑到終點線後方的停止位置
	s.finishCheck()
}

// goal 第一隻衝線的選手：宣布並記錄派彩。
func (s *BugBearRaceSystem) goal(r *raceRunner) {
	s.winner = r
	if cecile := s.findNpc(raceManagerCecile); cecile != nil {
		s.shout(cecile, fmt.Sprintf("第 %d $366 %s $367", s.round, r.nameID))
	}
	s.results[s.round] = raceResult{winner: r.number, payout: r.payout, finished: true}
	round, winner, payout := s.round, int16(r.number), r.payout
	s.persist(func(ctx context.Context) error { return s.store.Finish(ctx, round, winner, payout) })
	s.deps.Log.Info(fmt.Sprintf("食人妖精賽跑  場次=%d  優勝=%d號  派彩=%d  總投注=%d", round, winner, payout, s.totalBet))
}

func (s *BugBearRaceSystem) finishCheck() {
	for _, r := range s.runners {
		if r.segment != 5 {
			return
		}
	}
	s.endRace()
}

func (s *BugBearRaceSystem) endRace() {
	if s.winner == nil {
		s.results[s.round] = raceResult{} // 作廢
	}
	s.enter(raceEnd)
}

// clearRunners 移除選手、關門、清除投注（Java clearRunner）。
func (s *BugBearRaceSystem) clearRunners() {
	for _, r := range s.runners {
		npc := r.npc
		if s.world.GetNpc(npc.ID) != npc {
			continue
		}
		nearby := s.world.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
		handler.BroadcastToPlayers(nearby, handler.BuildRemoveObject(npc.ID))
		s.world.RemoveNpc(npc.ID)
	}
	s.runners = nil
	s.offers = nil
	s.totalBet = 0
	s.winner = nil
	s.setDoors(false)
}

// setDoors 開關賽道柵欄（門 808–812）。
func (s *BugBearRaceSystem) setDoors(open bool) {
	for _, door := range s.world.GetDoorsByMap(raceMapID) {
		if door.DoorID < 808 || door.DoorID > 812 {
			continue
		}
		if open && door.Open() {
			handler.BroadcastDoorOpen(door, s.deps)
		} else if !open && door.Close() {
			handler.BroadcastDoorClose(door, s.deps)
		}
	}
}

// announce 由波金、波麗大喊（Java sendMessage）。
func (s *BugBearRaceSystem) announce(msg string) {
	for _, id := range [...]int32{raceManagerParkin, raceManagerPory} {
		if npc := s.findNpc(id); npc != nil {
			s.shout(npc, msg)
		}
	}
}

func (s *BugBearRaceSystem) shout(npc *world.NpcInfo, msg string) {
	name := npc.NameID
	if name == "" {
		name = npc.Name
	}
	pkt := buildNpcChatPacket(npc.ID, 2, "<"+name+"> "+msg)
	for _, p := range s.world.GetNearbyPlayersInShowRange(npc.X, npc.Y, npc.MapID, 0, npc.ShowID, 50) {
		if p.Session != nil {
			p.Session.Send(pkt)
		}
	}
}

func (s *BugBearRaceSystem) findNpc(npcID int32) *world.NpcInfo {
	for _, npc := range s.world.NpcList() {
		if npc.NpcID == npcID && !npc.Dead {
			return npc
		}
	}
	return nil
}

func (s *BugBearRaceSystem) persist(fn func(ctx context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := fn(ctx); err != nil {
		s.deps.Log.Error("食人妖精賽跑存檔", zap.Int32("場次", s.round), zap.Error(err))
	}
}

// ---------- handler.RaceManager ----------

func (s *BugBearRaceSystem) IsManager(npcID int32) bool {
	return npcID == raceManagerCecile || npcID == raceManagerParkin || npcID == raceManagerPory
}

func (s *BugBearRaceSystem) TalkHTML() string {
	switch s.status {
	case raceReady:
		return "maeno1"
	case racePlaying:
		return "maeno3"
	default:
		return "maeno5"
	}
}

func (s *BugBearRaceSystem) StatusPage() []string {
	if len(s.runners) == 0 {
		return nil
	}
	page := make([]string, 0, len(s.runners)*3)
	for _, r := range s.runners {
		condition := "$610" // 普通
		if r.condition > 0 {
			condition = "$368" // 良好
		} else if r.condition < 0 {
			condition = "$370" // 不佳
		}
		page = append(page, r.nameID, condition, strconv.FormatFloat(r.winRate, 'f', -1, 64))
	}
	return page
}

func (s *BugBearRaceSystem) Shop(base *data.Shop) *data.Shop {
	shop := &data.Shop{SellingItems: s.offers}
	if base != nil {
		shop.NpcID = base.NpcID
		shop.PurchasingItems = base.PurchasingItems
	}
	return shop
}

func (s *BugBearRaceSystem) RecordBet(itemID, count int32) {
	round, number, ok := data.RaceTicketOf(itemID)
	if !ok || round != s.round || s.status != raceReady || count <= 0 {
		return
	}
	for _, r := range s.runners {
		if r.number == number {
			r.bets += count
			s.totalBet += int64(count) * int64(raceTicketPrice)
			return
		}
	}
}

func (s *BugBearRaceSystem) TicketPrice(itemID int32) (int32, bool) {
	round, number, ok := data.RaceTicketOf(itemID)
	if !ok {
		return 0, false
	}
	res, decided := s.results[round]
	switch {
	case !decided && round >= s.round:
		return 0, false // 還沒開獎
	case !decided:
		return 0, true // 查不到紀錄的舊彩券
	case !res.finished:
		return raceTicketPrice, true // 作廢場次原價收回
	case res.winner == number:
		return res.payout, true
	default:
		return 0, true
	}
}
