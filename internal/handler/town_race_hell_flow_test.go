package handler_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/system"
	"github.com/l1jgo/server/internal/world"
)

// callLog 記下競速與村莊介面收到的呼叫。
type callLog struct{ calls []string }

func (c *callLog) add(format string, args ...any) {
	c.calls = append(c.calls, fmt.Sprintf(format, args...))
}

type fakeRace struct{ callLog }

func (f *fakeRace) Join(_ *l1net.Session, p *world.PlayerInfo) { f.add("join %s", p.Name) }
func (f *fakeRace) Answer(p *world.PlayerInfo, accepted bool) {
	f.add("answer %s %v", p.Name, accepted)
}
func (f *fakeRace) Moved(p *world.PlayerInfo) { f.add("moved %s", p.Name) }
func (f *fakeRace) Leave(p *world.PlayerInfo) { f.add("leave %s", p.Name) }

type fakeTown struct{ callLog }

func (f *fakeTown) Talk(_ *l1net.Session, _ *world.PlayerInfo, npc *world.NpcInfo) bool {
	f.add("talk %d", npc.NpcID)
	return npc.NpcID == 70528
}
func (f *fakeTown) Action(_ *l1net.Session, _ *world.PlayerInfo, npc *world.NpcInfo, action string) bool {
	f.add("action %d %s", npc.NpcID, action)
	return npc.NpcID == 70528
}
func (f *fakeTown) TaxRate(int32) int32   { return 7 }
func (f *fakeTown) AddSales(int32, int64) {}

func TestRaceAndTownRequests(t *testing.T) {
	deps := newServerDeps(t)
	race, town := &fakeRace{}, &fakeTown{}
	deps.PolyRace, deps.Town = race, town
	p, sess := newPlayer(t, deps, 1, "甲")
	p.Level = 60
	npc := func(id, npcID int32) *world.NpcInfo {
		n := &world.NpcInfo{ID: id, NpcID: npcID, Impl: "L1Merchant", X: p.X, Y: p.Y + 1, MapID: p.MapID, HP: 1, MaxHP: 1}
		deps.World.AddNpc(n)
		return n
	}

	handler.HandleNpcAction(sess, request(npc(9001, 91002).ID, "ent"), deps)
	p.PendingYesNoType = 1256
	handler.HandleAttr(sess, request(uint16(1256), byte(1)), deps)
	step := func() {
		p.LastMoveTime = 0
		handler.HandleMove(sess, request(uint16(0), uint16(0), byte(0)), deps)
	}
	step() // 不在賽場
	deps.World.UpdatePosition(p.SessionID, 32768, 32849, handler.PolyRaceMapID, 0)
	step()
	if want := []string{"join 甲", "answer 甲 true", "moved 甲"}; !slices.Equal(race.calls, want) {
		t.Errorf("競速 %v，預期 %v", race.calls, want)
	}

	deps.World.UpdatePosition(p.SessionID, 33001, 33000, 4, 0)
	town.calls = nil
	adviser := npc(9002, 70528)
	handler.HandleNpcTalk(sess, request(adviser.ID), deps)
	handler.HandleNpcAction(sess, request(adviser.ID, "set"), deps)
	if want := []string{"talk 70528", "action 70528 set"}; !slices.Equal(town.calls, want) {
		t.Errorf("村莊 %v，預期 %v", town.calls, want)
	}
}

// 商店清單顯示的是含稅價，和實際扣款一樣。
func TestShopListShowsTaxedPrice(t *testing.T) {
	deps := newServerDeps(t)
	deps.Town, deps.Castle = &fakeTown{}, nil
	deps.Shop = system.NewShopSystem(deps)
	p, sess := newPlayer(t, deps, 1, "甲")
	const merchant = 70018
	deps.World.AddNpc(&world.NpcInfo{ID: 9001, NpcID: merchant, Impl: "L1Merchant", X: p.X, Y: p.Y + 1, MapID: p.MapID})
	var first *data.ShopItem
	if shop := deps.Shops.Get(merchant); shop != nil && len(shop.SellingItems) > 0 {
		first = shop.SellingItems[0]
	} else {
		t.Fatal("商人沒有賣東西")
	}
	handler.HandleNpcAction(sess, request(int32(9001), "buy"), deps)
	want := first.SellingPrice + first.SellingPrice*(15+7)/100 // 戰爭稅與村莊稅
	if !contains(drain(sess), packet.S_OPCODE_SELL_LIST, le32(want)) {
		t.Fatalf("定價 %d 應顯示 %d", first.SellingPrice, want)
	}
}

// 刑期未滿的角色不論存在哪裡，登入都回到地獄；村莊資料也要一起帶回來。
func TestLoginDuringHellSentence(t *testing.T) {
	deps := newServerDeps(t)
	db := connectFlowDB(t)
	deps.BuddyRepo, deps.ExcludeRepo = persist.NewBuddyRepo(db), persist.NewExcludeRepo(db)
	if _, err := deps.AccountRepo.Create(t.Context(), "hell", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	row := &persist.CharacterRow{
		AccountName: "hell", Name: "囚犯", Level: 50, HP: 100, MaxHP: 100, X: 33000, Y: 33000, MapID: 4,
		HellTime: 120, HomeTownID: 3, Contribution: 40, TownPay: 50,
	}
	if err := deps.CharRepo.Create(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	if err := deps.CharRepo.SaveCharacter(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	sess := newSession(t, 77)
	sess.AccountName = "hell"
	handler.HandleEnterWorld(sess, request("囚犯"), deps)
	p := deps.World.GetBySession(sess.ID)
	if p == nil {
		t.Fatal("應進入世界")
	}
	if p.MapID != handler.HellMapID || p.X != handler.HellX || p.HellTime != 120 {
		t.Fatalf("要回到地獄：地圖 %d 刑期 %d", p.MapID, p.HellTime)
	}
	if p.HomeTownID != 3 || p.Contribution != 40 || p.TownPay != 50 {
		t.Fatalf("村莊資料 %d %d %d", p.HomeTownID, p.Contribution, p.TownPay)
	}
}
