package system

// 食人妖精賽跑的意外：存檔失敗、選手卡住、觀眾與喊話、舊彩券。

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

type brokenRaceStore struct{ fakeRaceStore }

func (*brokenRaceStore) LoadAll(context.Context) ([]persist.RaceRound, error) {
	return nil, errors.New("讀不到")
}
func (*brokenRaceStore) Start(context.Context, int32) error { return errors.New("寫不進去") }

func TestRaceSurvivesBrokenStore(t *testing.T) {
	s := newRaceTestSystem(t, &fakeRaceStore{})
	s.store = &brokenRaceStore{}
	if s.Load(t.Context()) == nil {
		t.Fatal("讀不到紀錄要回報")
	}
	s.startReady() // 場次存不進去，比賽照常
	if s.status != raceReady || len(s.runners) != raceRunnerCount {
		t.Fatalf("階段 %d、選手 %d 隻", s.status, len(s.runners))
	}
}

// 選手卡住太久就作廢，彩券原價收回；查不到紀錄的舊彩券一文不值。
func TestStuckRaceIsVoided(t *testing.T) {
	s := newRaceTestSystem(t, &fakeRaceStore{})
	watcher := addSkillTestPlayer(s.world, &world.PlayerInfo{SessionID: 1, Session: newSkillTestSession(t, 1), CharID: 1, Name: "觀眾", X: 33522, Y: 32861, MapID: raceMapID})
	for _, id := range []int32{raceManagerCecile, raceManagerParkin, raceManagerPory} {
		s.world.AddNpc(world.NewNpc(s.deps.Npcs.Get(id), 33522, 32863, raceMapID, 0, nil))
	}
	s.round = 5
	s.startReady()
	if !hasOpcodePacket(drainSkillTestPackets(watcher.Session), packet.S_OPCODE_PUT_OBJECT) {
		t.Error("旁邊的人要看到選手出場")
	}
	s.announce("測試")
	if n := len(drainSkillTestPackets(watcher.Session)); n != 2 {
		t.Errorf("波金與波麗各喊一次，收到 %d 個", n)
	}
	ticket := data.RaceTicketID(s.round, s.runners[0].number)
	s.startPlaying()
	for _, r := range s.runners {
		r.interval = 24 * time.Hour // 動不了
	}
	s.Update(raceMaxRunTime)
	if price, ok := s.TicketPrice(ticket); s.status != raceEnd || !ok || price != raceTicketPrice {
		t.Errorf("階段 %d、彩券收購價 %d %v", s.status, price, ok)
	}
	if price, ok := s.TicketPrice(data.RaceTicketID(3, 1)); !ok || price != 0 {
		t.Errorf("沒有紀錄的場次 %d %v", price, ok)
	}

	// 選手被別的東西移走了，下一場照樣開始
	s.world.RemoveNpc(s.runners[0].npc.ID)
	s.startReady()
	if len(s.runners) != raceRunnerCount {
		t.Errorf("下一場有 %d 隻", len(s.runners))
	}
	base := &data.Shop{NpcID: raceManagerCecile, PurchasingItems: []*data.ShopItem{{ItemID: 1}}}
	if shop := s.Shop(base); shop.NpcID != raceManagerCecile || len(shop.PurchasingItems) != 1 || len(shop.SellingItems) != raceRunnerCount {
		t.Errorf("商店 %+v", shop)
	}

	drainSkillTestPackets(watcher.Session)
	s.goal(s.runners[0])
	if len(drainSkillTestPackets(watcher.Session)) != 1 {
		t.Error("賽西要宣布優勝")
	}
	// 沒有選手的樣板就沒有選手
	s.deps.Npcs = &data.NpcTable{}
	s.startReady()
	if len(s.runners) != 0 {
		t.Errorf("還有 %d 隻", len(s.runners))
	}
}

// 前面走不通時往右邊轉一格。
func TestRunnerTurnsWhenBlocked(t *testing.T) {
	s := newRaceTestSystem(t, &fakeRaceStore{})
	s.startReady()
	r := s.runners[0]
	for x := int32(33440); x < 33560; x++ {
		for y := int32(32820); y < 32900; y++ {
			for h := range 8 {
				if !s.maps.IsPassableIgnoreOccupant(raceMapID, x, y, h) && s.maps.IsPassableIgnoreOccupant(raceMapID, x, y, (h+1)&7) {
					s.world.UpdateNpcPosition(r.npc.ID, x, y, int16(h))
					s.step(r)
					want := (h + 1) & 7
					if r.npc.X != x+npcHeadingDX[want] || r.npc.Y != y+npcHeadingDY[want] {
						t.Fatalf("從 %d,%d 朝 %d 走到 %d,%d", x, y, h, r.npc.X, r.npc.Y)
					}
					return
				}
			}
		}
	}
	t.Fatal("賽場旁邊沒有障礙物")
}
