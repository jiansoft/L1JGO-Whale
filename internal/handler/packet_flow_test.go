package handler_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/system"
	"github.com/l1jgo/server/internal/world"
)

func TestClanPackets(t *testing.T) {
	db := newFlowDB(t)
	deps := newFlowDeps(t)
	deps.ClanRepo, deps.CharRepo = persist.NewClanRepo(db), persist.NewCharacterRepo(db)
	deps.Clan = system.NewClanSystem(deps)

	member := func(name string, class int16) (*world.PlayerInfo, *l1net.Session) {
		if _, err := persist.NewAccountRepo(db).Create(t.Context(), name, "pw-123456", "", ""); err != nil {
			t.Fatal(err)
		}
		row := &persist.CharacterRow{AccountName: name, Name: name, ClassType: class, Level: 50}
		if err := deps.CharRepo.Create(t.Context(), row); err != nil {
			t.Fatal(err)
		}
		p, sess := newPlayer(t, deps, row.ID, name)
		p.ClassType, p.Level, p.X = class, 50, 33000
		deps.World.UpdatePosition(p.SessionID, 33000, 33000, 4, 0)
		return p, sess
	}
	leader, ls := member("leader", 0)
	knight, ks := member("knight", 1)
	give(t, deps, leader, world.AdenaItemID, 30000)

	handler.HandleCreateClan(ls, request("測試盟"), deps)
	if leader.ClanID == 0 {
		t.Fatal("應建立血盟")
	}
	handler.HandleJoinClan(ks, request(), deps)
	handler.HandleClanJoinResponse(ls, leader, knight.CharID, true, deps)
	if knight.ClanID != leader.ClanID {
		t.Fatal("應加入血盟")
	}
	handler.HandleTitle(ls, request("knight", "先鋒"), deps)
	handler.HandleRankControl(ls, request(byte(1), byte(9), "knight"), deps)
	if knight.Title != "先鋒" || knight.ClanRank != 9 {
		t.Fatalf("稱號=%q 階級=%d", knight.Title, knight.ClanRank)
	}
	handler.HandleWhoPledge(ks, request(), deps)
	handler.HandlePledgeWatch(ls, request(byte(15), "公告"), deps)
	handler.HandleEmblemUpload(ls, request(), deps)
	handler.HandleEmblemDownload(ks, request(leader.ClanID), deps)
	for _, kind := range []byte{2, 3, 4, 5, 9} {
		handler.HandleRankControl(ks, request(kind, byte(0), ""), deps)
		drain(ks)
	}
	handler.HandleBanMember(ls, request("knight"), deps)
	if knight.ClanID != 0 {
		t.Fatal("應被驅逐")
	}
	handler.HandleLeaveClan(ls, request("測試盟"), deps)
	if leader.ClanID != 0 || deps.World.Clans.ClanCount() != 0 {
		t.Fatal("盟主離開應解散")
	}
}

type warehouseSpy struct {
	handler.WarehouseManager
	opened []int16
}

func (s *warehouseSpy) OpenWarehouse(_ *l1net.Session, _ *world.PlayerInfo, _ int32, whType int16) {
	s.opened = append(s.opened, whType)
}

func (s *warehouseSpy) OpenClanWarehouse(*l1net.Session, *world.PlayerInfo, int32) {
	s.opened = append(s.opened, handler.WhTypeClan)
}

// password 依客戶端編碼組出六位數密碼；負值代表未輸入。
func password(v int32) []any {
	table := [10]int32{994303243, 994303242, 994303241, 994303240, 994303247, 994303246, 994303245, 994303244, 994303235, 994303234}
	out := make([]any, 6)
	for i, div := 0, int32(100000); i < 6; i, div = i+1, div/10 {
		if v < 0 {
			out[i] = int32(0)
		} else {
			out[i] = table[v/div%10]
		}
	}
	return out
}

func TestWarehousePasswordPackets(t *testing.T) {
	db := newFlowDB(t)
	deps := newFlowDeps(t)
	deps.AccountRepo = persist.NewAccountRepo(db)
	spy := &warehouseSpy{}
	deps.Warehouse = spy
	if _, err := deps.AccountRepo.Create(t.Context(), "甲", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	p, sess := newPlayer(t, deps, 1, "甲")
	p.Level = 50
	deps.World.AddNpc(&world.NpcInfo{ID: 500, NpcID: 60028, MapID: 4, X: p.X, Y: p.Y})

	change := func(old, new int32) {
		handler.HandleWarehousePassword(sess, request(append(append([]any{byte(0)}, password(old)...), password(new)...)...), deps)
		drain(sess)
	}
	open := func(whType byte, pw int32) {
		handler.HandleWarehousePassword(sess, request(append(append([]any{whType}, password(pw)...), int32(500))...), deps)
		drain(sess)
	}
	stored := func() int32 {
		acc, err := deps.AccountRepo.Load(context.Background(), "甲")
		if err != nil {
			t.Fatal(err)
		}
		return acc.WarehousePassword
	}

	change(-1, -1)
	change(-1, 123456)
	change(111111, 222222) // 舊密碼錯誤
	change(123456, 123456) // 新舊相同
	if p.WarehousePassword != 123456 || stored() != 123456 {
		t.Fatalf("密碼=%d/%d", p.WarehousePassword, stored())
	}
	change(123456, 654321)
	if stored() != 654321 {
		t.Fatalf("密碼=%d", stored())
	}

	open(1, 123456) // 密碼錯誤
	open(1, -1)
	if len(spy.opened) != 0 {
		t.Fatal("密碼錯誤不可開啟倉庫")
	}
	p.Level = 1
	open(1, 654321) // 等級不足
	p.Level = 50
	open(2, 654321) // 沒有血盟
	p.ClanID, p.ClanRank = 1, 2
	open(2, 654321) // 一般成員
	p.ClanRank = 10
	open(2, 654321)
	open(1, 654321)
	open(4, 654321)
	p.ClassType = 2
	open(1, 654321)
	want := []int16{handler.WhTypeClan, handler.WhTypePersonal, handler.WhTypeCharacter, handler.WhTypeElf}
	if len(spy.opened) != len(want) {
		t.Fatalf("開啟=%v", spy.opened)
	}
	for i, w := range want {
		if spy.opened[i] != w {
			t.Fatalf("開啟=%v，預期 %v", spy.opened, want)
		}
	}
}

func TestBoardPackets(t *testing.T) {
	db := newFlowDB(t)
	deps := newFlowDeps(t)
	deps.BoardRepo = persist.NewBoardRepo(db)
	deps.NpcSvc = system.NewNpcServiceSystem(deps)
	deps.Config.Gameplay.BoardPostCost, deps.Config.Gameplay.BoardPageSize = 300, 8
	author, as := newPlayer(t, deps, 1, "甲")
	_, os := newPlayer(t, deps, 2, "乙")
	npcID := int32(0)
	for id := int32(1); id < 100000 && npcID == 0; id++ {
		if handler.IsBoardNpc(id) {
			npcID = id
		}
	}
	const board = int32(600)
	deps.World.AddNpc(&world.NpcInfo{ID: board, NpcID: npcID, MapID: 4, X: author.X, Y: author.Y})
	posts := func() []persist.BoardPost {
		list, err := deps.BoardRepo.ListPage(context.Background(), 0, 8)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	before := len(posts())

	handler.HandleBoardWrite(as, request(board, "標題", "內容"), deps) // 沒錢
	give(t, deps, author, world.AdenaItemID, 1000)
	handler.HandleBoardWrite(as, request(int32(1), "標題", "內容"), deps) // 不是佈告欄
	handler.HandleBoardWrite(as, request(board, strings.Repeat("長", 17), "內容"), deps)
	handler.HandleBoardWrite(as, request(board, "標題", strings.Repeat("長", 1001)), deps)
	if len(posts()) != before || total(author, world.AdenaItemID) != 1000 {
		t.Fatal("無效的發文不應寫入或扣款")
	}
	handler.HandleBoardWrite(as, request(board, "標題", "內容"), deps)
	list := posts()
	if len(list) != before+1 || total(author, world.AdenaItemID) != 700 {
		t.Fatalf("文章=%d 金=%d", len(list), total(author, world.AdenaItemID))
	}
	id := list[0].ID

	handler.HandleBoardOrPlate(as, request(board), deps)
	handler.HandleBoardBack(as, request(board, id), deps)
	handler.HandleBoardRead(as, request(board, id), deps)
	handler.HandleBoardRead(as, request(board, int32(999999)), deps)
	if len(drain(as)) == 0 {
		t.Fatal("應回傳佈告欄內容")
	}
	handler.HandleBoardDelete(os, request(board, id), deps)
	if len(posts()) != before+1 {
		t.Fatal("非作者不可刪除")
	}
	handler.HandleBoardDelete(as, request(board, id), deps)
	handler.HandleBoardDelete(as, request(board, id), deps)
	if len(posts()) != before {
		t.Fatal("作者應可刪除")
	}
}

func TestPrivateShopPackets(t *testing.T) {
	deps := newFlowDeps(t)
	deps.PrivShop = system.NewPrivateShopSystem(deps)
	seller, ss := newPlayer(t, deps, 1, "甲")
	buyer, bs := newPlayer(t, deps, 2, "乙")
	goods := give(t, deps, seller, 40010, 10)
	worn := give(t, deps, seller, 1, 1)
	want := give(t, deps, buyer, 40010, 5)
	give(t, deps, buyer, world.AdenaItemID, 1000)

	open := func(obj, price, count int32) {
		handler.HandleShop(ss, request(byte(0), uint16(1), obj, price, count, uint16(0)), deps)
		drain(ss)
	}
	worn.Equipped = true
	open(worn.ObjectID, 100, 1)
	open(999999, 100, 1)
	open(goods.ObjectID, 0, 1)
	open(goods.ObjectID, 100, 0)
	if seller.PrivateShop {
		t.Fatal("無有效品項不應開店")
	}
	open(goods.ObjectID, 100, 50) // 超過持有量應截到 10
	if !seller.PrivateShop || seller.ShopSellList[0].SellTotal != 10 {
		t.Fatal("應開店且數量上限為持有量")
	}
	drain(bs) // 開店廣播
	handler.HandleQueryPrivateShop(bs, request(byte(0), seller.CharID), deps)
	handler.HandleQueryPrivateShop(bs, request(byte(1), seller.CharID), deps)
	if n := len(drain(bs)); n != 2 {
		t.Fatalf("清單封包=%d，預期出售與收購各一", n)
	}
	handler.HandleBuySell(bs, request(seller.CharID, byte(0), uint16(1), int32(0), int32(3)), deps)
	if total(buyer, 40010) != 8 || total(seller, 40010) != 7 || total(seller, world.AdenaItemID) != 300 {
		t.Fatalf("買 3 個後 買方=%d 賣方=%d 金=%d", total(buyer, 40010), total(seller, 40010), total(seller, world.AdenaItemID))
	}
	handler.HandleShop(ss, request(byte(1)), deps)
	if seller.PrivateShop {
		t.Fatal("應收攤")
	}

	// 收購：seller 以每個 50 收購
	handler.HandleShop(ss, request(byte(0), uint16(0), uint16(1), goods.ObjectID, int32(50), int32(2)), deps)
	handler.HandleQueryPrivateShop(bs, request(byte(1), seller.CharID), deps)
	handler.HandleBuySell(bs, request(seller.CharID, byte(1), uint16(1), want.ObjectID, int32(2), byte(0)), deps)
	if total(seller, 40010) != 9 || total(buyer, 40010) != 6 || total(seller, world.AdenaItemID) != 200 {
		t.Fatalf("收購後 賣方=%d 買方=%d 金=%d", total(seller, 40010), total(buyer, 40010), total(seller, world.AdenaItemID))
	}
}

func TestPartyPackets(t *testing.T) {
	deps := newFlowDeps(t)
	deps.Party = system.NewPartySystem(deps)
	var players []*world.PlayerInfo
	var sessions []*l1net.Session
	for i, name := range []string{"A", "B", "C"} {
		p, sess := newPlayer(t, deps, int32(i+1), name)
		p.X = 33000
		deps.World.UpdatePosition(p.SessionID, 33000, 33000, 4, 0)
		players, sessions = append(players, p), append(sessions, sess)
	}
	a, b, c := players[0], players[1], players[2]
	invite := func(from int, to *world.PlayerInfo) {
		handler.HandleInviteParty(sessions[from], request(byte(0), to.CharID), deps)
		handler.HandlePartyInviteResponse(to, players[from].CharID, true, deps)
	}
	invite(0, b)
	invite(0, c)
	handler.HandleWhoParty(sessions[0], request(), deps)
	handler.HandleInviteParty(sessions[0], request(byte(3), b.CharID), deps)
	if !b.PartyLeader {
		t.Fatal("B 應為隊長")
	}
	handler.HandleBanishParty(sessions[1], request("C"), deps)
	if c.PartyID != 0 {
		t.Fatal("C 應被踢出")
	}
	handler.HandleLeaveParty(sessions[0], request(), deps)
	if a.PartyID != 0 || b.PartyID != 0 {
		t.Fatal("應解散")
	}
	handler.HandleLeaveParty(sessions[0], request(), deps)

	chat := deps.World.ChatParties
	handler.HandleInviteParty(sessions[0], request(byte(2), "B"), deps)
	handler.HandleChatPartyInviteResponse(b, a.CharID, true, deps)
	handler.HandlePartyControl(sessions[0], request(byte(3), "C"), deps)
	handler.HandleChatPartyInviteResponse(c, a.CharID, true, deps)
	handler.HandlePartyControl(sessions[0], request(byte(2)), deps)
	handler.HandlePartyControl(sessions[0], request(byte(0), "C"), deps)
	handler.HandlePartyControl(sessions[1], request(byte(1)), deps)
	if chat.IsInParty(a.CharID) || chat.IsInParty(b.CharID) || chat.IsInParty(c.CharID) {
		t.Fatal("聊天隊伍應清空")
	}
}

type auctionSpy struct {
	handler.AuctionManager
	bids [][2]int64
}

func (s *auctionSpy) PlaceBid(_ *l1net.Session, _ *world.PlayerInfo, houseID int32, amount int64) bool {
	s.bids = append(s.bids, [2]int64{int64(houseID), amount})
	return true
}

type mailSpy struct{ calls []string }

func (s *mailSpy) OpenMailbox(*l1net.Session, *world.PlayerInfo, int16) { s.add("open") }
func (s *mailSpy) ReadMail(*l1net.Session, *world.PlayerInfo, int32, int16) {
	s.add("read")
}
func (s *mailSpy) SendMail(_ *l1net.Session, _ *world.PlayerInfo, to string, _ []byte) {
	s.add("send:" + to)
}
func (s *mailSpy) SendClanMail(_ *l1net.Session, _ *world.PlayerInfo, name string, _ []byte) {
	s.add("clan:" + name)
}
func (s *mailSpy) SendLetter(_ *l1net.Session, _ *world.PlayerInfo, _ *world.InvItem, to string, text []byte) {
	s.add(fmt.Sprintf("letter:%s:%d", to, len(text)))
}
func (s *mailSpy) DeleteMail(*l1net.Session, *world.PlayerInfo, int32, byte)    { s.add("delete") }
func (s *mailSpy) MoveToStorage(*l1net.Session, *world.PlayerInfo, int32, byte) { s.add("store") }
func (s *mailSpy) BulkDelete(_ *l1net.Session, _ *world.PlayerInfo, _ byte, ids []int32) {
	s.add("bulk:" + strings.Repeat(".", len(ids)))
}
func (s *mailSpy) add(c string) { s.calls = append(s.calls, c) }

func TestMailAndAuctionPackets(t *testing.T) {
	deps := newFlowDeps(t)
	mail, auction := &mailSpy{}, &auctionSpy{}
	deps.Mail, deps.Auction = mail, auction
	p, sess := newPlayer(t, deps, 1, "甲")

	for _, req := range [][]any{
		{byte(0x00)}, {byte(0x01)}, {byte(0x10), int32(1)}, {byte(0x11)},
		{byte(0x20), uint16(0), "乙", byte(1), byte(0)}, {byte(0x21), uint16(0), "月光", byte(1), byte(0)},
		{byte(0x30), int32(1)}, {byte(0x40), int32(1)}, {byte(0x60), int32(2), int32(1), int32(2)},
		{byte(0x60), int32(0)}, {byte(0x61), int32(101)}, // 沒有要刪的、一次太多封都不理會
	} {
		handler.HandleMail(sess, request(req...), deps)
	}
	if got := strings.Join(mail.calls, ","); got != "open,open,read,read,send:乙,clan:月光,delete,store,bulk:.." {
		t.Fatalf("信件呼叫=%s", got)
	}

	bid := func(amount int32, action string) {
		handler.HandleAuctionBid(sess, request(int32(1), amount, byte(0), action), p, deps)
	}
	bid(5000, "agapply 262145")
	bid(5000, "agapply x")
	bid(0, "agapply 262145")
	bid(-1, "agapply 262145")
	p.PendingAuctionHouseID = 262146
	bid(6000, "")
	bid(7000, "") // 暫存編號只用一次
	if len(auction.bids) != 2 || auction.bids[0] != [2]int64{262145, 5000} || auction.bids[1] != [2]int64{262146, 6000} {
		t.Fatalf("出價=%v", auction.bids)
	}
}
