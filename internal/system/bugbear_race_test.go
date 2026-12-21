package system

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/data/datatest"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

type fakeRaceStore struct {
	rounds   []persist.RaceRound
	started  []int32
	finished map[int32]persist.RaceRound
}

func (f *fakeRaceStore) LoadAll(context.Context) ([]persist.RaceRound, error) { return f.rounds, nil }
func (f *fakeRaceStore) Start(_ context.Context, round int32) error {
	f.started = append(f.started, round)
	return nil
}
func (f *fakeRaceStore) Finish(_ context.Context, round int32, winner int16, payout int32) error {
	if f.finished == nil {
		f.finished = make(map[int32]persist.RaceRound)
	}
	f.finished[round] = persist.RaceRound{Round: round, Winner: winner, Payout: payout, Finished: true}
	return nil
}

// loadRaceMap 只載入亞丁大陸（map 4）的真實地形。
func loadRaceMap(t *testing.T) *data.MapDataTable {
	t.Helper()
	dir := t.TempDir()
	yml := "maps:\n  - map_id: 4\n    start_x: 32448\n    end_x: 34303\n    start_y: 32064\n    end_y: 33599\n    penalty: true\n"
	if err := os.WriteFile(filepath.Join(dir, "maps.yaml"), []byte(yml), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := data.LoadMapData(filepath.Join(dir, "maps.yaml"), "../../map")
	if err != nil {
		t.Fatal(err)
	}
	if m.GetInfo(4) == nil {
		t.Skip("沒有 map/4.txt")
	}
	return m
}

func newRaceTestSystem(t *testing.T, store *fakeRaceStore) *BugBearRaceSystem {
	t.Helper()
	npcs, err := datatest.Npcs()
	if err != nil {
		t.Fatal(err)
	}
	ws := world.NewState()
	deps := &handler.Deps{World: ws, Npcs: npcs, Log: zap.NewNop()}
	s := NewBugBearRaceSystem(ws, loadRaceMap(t), deps, store)
	if err := s.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	return s
}

func runRace(s *BugBearRaceSystem, d time.Duration, until func() bool) {
	for elapsed := time.Duration(0); elapsed < d && !until(); elapsed += 200 * time.Millisecond {
		s.Update(200 * time.Millisecond)
	}
}

func TestBugBearRaceFullRound(t *testing.T) {
	store := &fakeRaceStore{rounds: []persist.RaceRound{
		{Round: 7, Winner: 3, Payout: 900, Finished: true},
		{Round: 8}, // 上次停機沒跑完
	}}
	s := newRaceTestSystem(t, store)

	// 停機前沒跑完的場次原價收回、舊場次照結果派彩
	if p, ok := s.TicketPrice(data.RaceTicketID(8, 1)); !ok || p != raceTicketPrice {
		t.Fatalf("作廢場次 price=%d ok=%v", p, ok)
	}
	if p, ok := s.TicketPrice(data.RaceTicketID(7, 3)); !ok || p != 900 {
		t.Fatalf("第 7 場優勝 price=%d ok=%v", p, ok)
	}
	if p, ok := s.TicketPrice(data.RaceTicketID(7, 4)); !ok || p != 0 {
		t.Fatalf("第 7 場落敗 price=%d ok=%v", p, ok)
	}

	if s.TalkHTML() != "maeno5" || len(s.Shop(nil).SellingItems) != 0 {
		t.Fatal("等待期間不應販售彩券")
	}
	runRace(s, 2*time.Minute, func() bool { return s.status == raceReady })
	if s.status != raceReady || s.round != 9 || len(store.started) != 1 {
		t.Fatalf("應開始第 9 場售票 status=%d round=%d started=%v", s.status, s.round, store.started)
	}
	offers := s.Shop(nil).SellingItems
	if len(offers) != raceRunnerCount || s.TalkHTML() != "maeno1" || len(s.StatusPage()) != 15 {
		t.Fatalf("售票中 offers=%d html=%s", len(offers), s.TalkHTML())
	}

	// 每位選手都有人押，第一位多押兩張
	for i, o := range offers {
		count := int32(1)
		if i == 0 {
			count = 3
		}
		s.RecordBet(o.ItemID, count)
	}
	s.RecordBet(data.RaceTicketID(8, 1), 100) // 舊場次不算
	if s.totalBet != int64(raceTicketPrice)*int64(raceRunnerCount+2) {
		t.Fatalf("totalBet=%d", s.totalBet)
	}
	if _, ok := s.TicketPrice(offers[0].ItemID); ok {
		t.Fatal("還沒開獎不應收購")
	}

	runRace(s, 10*time.Minute, func() bool { return s.status == racePlaying })
	if s.status != racePlaying || len(s.Shop(nil).SellingItems) != 0 || s.TalkHTML() != "maeno3" {
		t.Fatalf("應已開跑並停止售票 status=%d", s.status)
	}

	runRace(s, raceMaxRunTime, func() bool { return s.status != racePlaying })
	if s.status != raceEnd || s.winner == nil {
		for _, r := range s.runners {
			t.Logf("選手 %d 卡在 (%d,%d) 賽段 %d", r.number, r.npc.X, r.npc.Y, r.segment)
		}
		t.Fatalf("選手應全部跑完 status=%d winner=%v", s.status, s.winner)
	}

	pool := int64(raceTicketPrice) * int64(raceRunnerCount+2) * 9 / 10
	want := int32(pool / int64(s.winner.bets))
	got, ok := s.TicketPrice(data.RaceTicketID(9, s.winner.number))
	if !ok || got != want {
		t.Fatalf("優勝派彩=%d ok=%v want %d", got, ok, want)
	}
	if rec := store.finished[9]; rec.Winner != int16(s.winner.number) || rec.Payout != want {
		t.Fatalf("存檔結果=%+v", rec)
	}
	for _, r := range s.runners {
		if r != s.winner {
			if p, ok := s.TicketPrice(data.RaceTicketID(9, r.number)); !ok || p != 0 {
				t.Fatalf("落敗彩券 price=%d ok=%v", p, ok)
			}
		}
	}

	// 30 秒後回到等待，再 60 秒開下一場並換掉選手
	old := s.runners[0].npc
	runRace(s, 2*time.Minute, func() bool { return s.status == raceReady })
	if s.round != 10 || s.world.GetNpc(old.ID) != nil {
		t.Fatalf("下一場 round=%d，舊選手應移除", s.round)
	}
}

func TestRaceTicketID(t *testing.T) {
	id := data.RaceTicketID(123, 20)
	round, runner, ok := data.RaceTicketOf(id)
	if !ok || round != 123 || runner != 20 {
		t.Fatalf("RaceTicketOf(%d)=%d,%d,%v", id, round, runner, ok)
	}
	for _, bad := range []int32{data.RaceTicketItemID, 40308, data.RaceTicketID(5, 0), data.RaceTicketID(5, 21)} {
		if _, _, ok := data.RaceTicketOf(bad); ok {
			t.Fatalf("%d 不是彩券", bad)
		}
	}
}
