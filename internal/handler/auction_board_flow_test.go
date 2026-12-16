package handler_test

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

type fakeAuction struct {
	entries map[int32]*persist.AuctionEntry
	bidding map[string]bool
}

func (f *fakeAuction) GetEntriesForTown(int32, int32) (out []*persist.AuctionEntry) {
	for _, e := range f.entries {
		out = append(out, e)
	}
	return out
}
func (f *fakeAuction) GetEntry(id int32) *persist.AuctionEntry { return f.entries[id] }
func (f *fakeAuction) PlaceBid(*l1net.Session, *world.PlayerInfo, int32, int64) bool {
	return true
}
func (f *fakeAuction) IsAlreadyBidding(name string) bool     { return f.bidding[name] }
func (f *fakeAuction) CreateSale(*persist.AuctionEntry) bool { return true }

// 拍賣公告欄：查看、地圖、申請競標的資格檢查。
func TestAuctionBoardActions(t *testing.T) {
	deps := newFlowDeps(t)
	auction := &fakeAuction{
		entries: map[int32]*persist.AuctionEntry{262145: {HouseID: 262145, HouseName: "小屋", Deadline: time.Now().Add(time.Hour), Price: 100000}},
		bidding: map[string]bool{},
	}
	deps.Auction = auction
	p, sess := newPlayer(t, deps, 1, "甲")
	board := &world.NpcInfo{ID: world.NextNpcID(), NpcID: 70001, Impl: "L1AuctionBoard", MapID: 4, X: p.X + 1, Y: p.Y, HP: 1, MaxHP: 1}
	deps.World.AddNpc(board)
	act := func(cmd, extra string) [][]byte {
		handler.HandleNpcAction(sess, request(board.ID, cmd, extra), deps)
		return drain(sess)
	}

	for _, c := range [][2]string{{"select", "262145"}, {"map", "262145"}, {"select", "999"}, {"select", "x"}, {"select", ""}, {"unknown", "262145"}} {
		act(c[0], c[1])
	}
	apply := func() bool {
		p.PendingAuctionHouseID = 0
		act("apply", "262145")
		return p.PendingAuctionHouseID == 262145
	}
	p.ClassType = 1
	if apply() {
		t.Fatal("非王族不可競標")
	}
	p.ClassType = 0
	if apply() {
		t.Fatal("沒有血盟不可競標")
	}
	clan := &world.ClanInfo{ClanID: 5, ClanName: "盟", LeaderID: 999, Members: map[int32]*world.ClanMember{}}
	deps.World.Clans.AddClan(clan)
	p.ClanID = 5
	if apply() {
		t.Fatal("非盟主不可競標")
	}
	clan.LeaderID = p.CharID
	p.Level = 10
	if apply() {
		t.Fatal("15 級以下不可競標")
	}
	p.Level = 50
	clan.HasHouse = 1
	if apply() {
		t.Fatal("已有小屋不可競標")
	}
	clan.HasHouse = 0
	auction.bidding[p.Name] = true
	if apply() {
		t.Fatal("已在競標別間不可再競標")
	}
	auction.bidding[p.Name] = false
	if !apply() {
		t.Fatal("符合資格應記下競標的小屋")
	}
}

// 倉庫清單：強化值顯示在名稱前、堆疊數量接在名稱後，精靈倉庫不帶手續費。
func TestWarehouseListPacket(t *testing.T) {
	_, sess := newPlayer(t, newFlowDeps(t), 1, "甲")
	items := []*world.WarehouseCache{
		{TempObjID: 1, Name: "劍", EnchantLvl: 7, Count: 1, Identified: true, UseType: 1},
		{TempObjID: 2, Name: "盾", EnchantLvl: -2, Count: 1},
		{TempObjID: 3, Name: "藥水", Count: 30, Identified: true},
	}
	for _, typ := range []int16{handler.WhTypePersonal, handler.WhTypeClan, handler.WhTypeElf} {
		handler.SendWarehouseList(sess, 77, typ, items, 30)
		pk := drain(sess)
		if len(pk) != 1 || !contains(pk, pk[0][0], []byte("+7 ")) || !contains(pk, pk[0][0], []byte("-2 ")) {
			t.Errorf("倉庫類型 %d 封包內容錯誤", typ)
		}
		if len(pk) == 1 && (!contains(pk, pk[0][0], []byte(" (30)")) || contains(pk, pk[0][0], []byte(" (1)"))) {
			t.Errorf("倉庫類型 %d：數量大於 1 要接在名稱後面，等於 1 不加", typ)
		}
	}
}
