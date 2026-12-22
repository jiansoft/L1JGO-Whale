package handler_test

// 血盟小屋：管家、拍賣出價與結標、賣屋、地下盟屋的端到端流程。

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/system"
	"github.com/l1jgo/server/internal/world"
)

const (
	houseID    int32 = 262145
	keeperID   int32 = 50527
	keeperObj  int32 = 7001
	boardObj   int32 = 7002
	upgradeFee int32 = 5_000_000
)

type estate struct {
	deps    *handler.Deps
	auction *system.AuctionSystem
}

func newEstate(t *testing.T) *estate {
	t.Helper()
	deps := newServerDeps(t)
	deps.Config.Gameplay.HouseTaxInterval = 10
	deps.World.AddNpc(&world.NpcInfo{ID: keeperObj, NpcID: keeperID, Impl: "L1Housekeeper", MapID: 4, X: 33421, Y: 32823})
	deps.World.AddNpc(&world.NpcInfo{ID: boardObj, NpcID: 81161, Impl: "L1AuctionBoard", MapID: 4, X: 33421, Y: 32823})
	return &estate{deps: deps, auction: deps.Auction.(*system.AuctionSystem)}
}

// lord 建立一位王族盟主與血盟。
func (e *estate) lord(t *testing.T, id int32, name string, house int32, adena int32) *world.PlayerInfo {
	t.Helper()
	p, _ := newPlayer(t, e.deps, id, name)
	p.X, p.Y, p.Level, p.ClassType, p.ClanID = 33421, 32822, 50, 0, 900+id
	e.deps.World.Clans.AddClan(&world.ClanInfo{
		ClanID: p.ClanID, ClanName: name + "盟", LeaderID: id, LeaderName: name, HasHouse: house,
		Members: map[int32]*world.ClanMember{id: {CharID: id, CharName: name}},
	})
	e.deps.World.Clans.AddMember(p.ClanID, &world.ClanMember{CharID: id, CharName: name})
	if adena > 0 {
		give(t, e.deps, p, world.AdenaItemID, adena)
	}
	return p
}

// delist 移除資料表預設的上架紀錄，模擬小屋已經有主人。
func (e *estate) delist() {
	entry := e.auction.GetEntry(houseID)
	entry.OldOwnerID, entry.Deadline = 99999, time.Now().Add(-time.Hour)
	e.settle()
}

func (e *estate) act(p *world.PlayerInfo, objID int32, action string) {
	handler.HandleNpcAction(p.Session, request(objID, action), e.deps)
	drain(p.Session)
}

func (e *estate) amount(p *world.PlayerInfo, objID, amount int32, action string) {
	handler.HandleHypertextInputResult(p.Session, request(objID, amount, byte(0), action), e.deps)
	drain(p.Session)
}

func (e *estate) settle() {
	for range 100_000 {
		e.auction.Update(0)
		if e.auction.GetEntry(houseID) == nil {
			return
		}
	}
}

func (e *estate) house(p *world.PlayerInfo) int32 {
	return e.deps.World.Clans.GetClan(p.ClanID).HasHouse
}

func adena(p *world.PlayerInfo) int32 { return total(p, world.AdenaItemID) }

func TestHouseSellBidAndSettle(t *testing.T) {
	e := newEstate(t)
	seller := e.lord(t, 1, "賣家", houseID, 0)
	e.delist()
	first := e.lord(t, 2, "甲標", 0, 1_000_000)
	second := e.lord(t, 3, "乙標", 0, 1_000_000)

	handler.HandleNpcTalk(seller.Session, request(keeperObj), e.deps)
	handler.HandleNpcTalk(first.Session, request(keeperObj), e.deps)

	// 上架：價格低於下限不受理
	e.act(seller, keeperObj, "agsell")
	e.amount(seller, keeperObj, 10, "agsell 262145")
	if e.auction.GetEntry(houseID) != nil {
		t.Fatal("價格過低不應上架")
	}
	e.act(seller, keeperObj, "agsell")
	e.amount(seller, keeperObj, 200_000, "agsell 262145")
	entry := e.auction.GetEntry(houseID)
	if entry == nil || entry.Price != 200_000 || entry.OldOwnerID != seller.CharID {
		t.Fatalf("上架內容 %+v", entry)
	}
	e.act(seller, keeperObj, "agsell") // 已上架

	handler.HandleNpcTalk(first.Session, request(boardObj), e.deps)
	e.act(first, boardObj, "select,262145")
	e.act(first, boardObj, "map,262145")

	bid := func(p *world.PlayerInfo, price int32) {
		e.act(p, boardObj, "apply,262145")
		e.amount(p, boardObj, price, "agapply 262145")
	}
	bid(first, 100) // 低於底價
	if adena(first) != 1_000_000 {
		t.Fatal("出價不足不應扣款")
	}
	bid(first, 300_000)
	if adena(first) != 700_000 || entry.BidderID != first.CharID {
		t.Fatalf("首標 %d", adena(first))
	}
	bid(second, 300_000)   // 必須高於目前出價
	bid(second, 2_000_000) // 金幣不足
	if adena(second) != 1_000_000 {
		t.Fatal("不成立的出價不應扣款")
	}
	bid(second, 400_000)
	if adena(first) != 1_000_000 || adena(second) != 600_000 || entry.Price != 400_000 {
		t.Fatalf("超標後 甲=%d 乙=%d", adena(first), adena(second))
	}
	bid(second, 500_000) // 已在競標中，不可再申請
	if adena(second) != 600_000 {
		t.Fatal("同一人不可重複出價")
	}

	entry.Deadline = time.Now().Add(-time.Hour)
	e.settle()
	if e.house(second) != houseID || e.house(seller) != 0 {
		t.Fatalf("小屋未轉移 賣家=%d 得標=%d", e.house(seller), e.house(second))
	}
	if adena(seller) != 360_000 {
		t.Fatalf("賣家應收九成 %d", adena(seller))
	}
}

func TestHouseAuctionWithoutOwnerAndCancel(t *testing.T) {
	e := newEstate(t)
	seller := e.lord(t, 1, "賣家", houseID, 0)
	e.delist()
	list := func() {
		e.act(seller, keeperObj, "agsell")
		e.amount(seller, keeperObj, 200_000, "agsell 262145")
	}

	// 無人出價：取消上架，小屋留給原主
	list()
	e.auction.GetEntry(houseID).Deadline = time.Now().Add(-time.Hour)
	e.settle()
	if e.auction.GetEntry(houseID) != nil || e.house(seller) != houseID {
		t.Fatal("無人出價應取消並保留小屋")
	}

	// 無原屋主且無人出價：延期
	list()
	entry := e.auction.GetEntry(houseID)
	entry.OldOwnerID, entry.Deadline = 0, time.Now().Add(-time.Hour)
	for range 100_000 {
		e.auction.Update(0)
		if entry.Deadline.After(time.Now()) {
			break
		}
	}
	if !entry.Deadline.After(time.Now()) {
		t.Fatal("應延期")
	}
}

func TestHouseKeeperServices(t *testing.T) {
	e := newEstate(t)
	owner := e.lord(t, 1, "屋主", houseID, upgradeFee-1)
	guest := e.lord(t, 2, "訪客", 0, upgradeFee)
	e.delist()

	// 地下盟屋：未購買、金幣不足、購買、重複購買
	e.act(owner, keeperObj, "hall")
	e.act(owner, keeperObj, "upgrade")
	if adena(owner) != upgradeFee-1 || owner.MapID != 4 {
		t.Fatal("金幣不足不應購買")
	}
	give(t, e.deps, owner, world.AdenaItemID, upgradeFee+1)
	before := adena(owner)
	e.act(owner, keeperObj, "upgrade")
	e.act(owner, keeperObj, "upgrade")
	if before-adena(owner) != upgradeFee {
		t.Fatalf("應只扣一次 %d", before-adena(owner))
	}
	e.act(owner, keeperObj, "hall")
	if owner.MapID != 5068 {
		t.Fatalf("應進入地下盟屋 map=%d", owner.MapID)
	}

	// 傳送與改名只限自己的小屋
	for _, action := range []string{"tel0", "tel1", "tel2", "tel3", "name", "upgrade", "hall", "agsell"} {
		e.act(guest, keeperObj, action)
	}
	if guest.MapID != 4 || guest.X != 33421 || adena(guest) != upgradeFee || e.auction.GetEntry(houseID) != nil {
		t.Fatal("非屋主不可使用管家服務")
	}
	owner.MapID, owner.X, owner.Y = 4, 33421, 32822
	e.act(owner, keeperObj, "tel0")
	if owner.X != 33419 || owner.Y != 32810 {
		t.Fatalf("傳送到倉庫 %d,%d", owner.X, owner.Y)
	}
	owner.X, owner.Y = 33421, 32822
	e.act(owner, keeperObj, "name")
	if owner.PendingYesNoData != houseID {
		t.Fatal("應等待改名確認")
	}
	handler.HandleHouseRename(owner.Session, owner, houseID, "  新家  ", e.deps)
	handler.HandleHouseRename(owner.Session, owner, houseID, "   ", e.deps)
	states, err := e.deps.HouseRepo.LoadAll(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range states {
		if s.HouseID == houseID && s.HouseName != "新家" {
			t.Fatalf("屋名 %q", s.HouseName)
		}
	}
}

// 管家服務的邊界：其他小屋的管家、各個傳送點、有地下盟屋之外的大廳、賣屋價格與資格檢查。
func TestHouseKeeperEdges(t *testing.T) {
	e := newEstate(t)
	owner := e.lord(t, 1, "屋主", houseID, upgradeFee*2)
	e.delist()

	var otherKeeper int32
	for id := int32(50000); id < 60000 && otherKeeper == 0; id++ {
		if loc := e.deps.Houses.GetByKeeper(id); loc != nil && loc.HouseID != houseID {
			otherKeeper = id
		}
	}
	if otherKeeper == 0 {
		t.Fatal("資料中應有第二間小屋")
	}
	const otherObj int32 = 7010
	e.deps.World.AddNpc(&world.NpcInfo{ID: otherObj, NpcID: otherKeeper, Impl: "L1Housekeeper", MapID: 4, X: 33421, Y: 32823})
	for _, action := range []string{"name", "tel0", "tel1", "upgrade", "hall", "agsell"} {
		e.act(owner, otherObj, action) // 不是自己小屋的管家
	}
	if adena(owner) != upgradeFee*2 || owner.PendingSellHouseID != 0 || owner.PendingYesNoType != 0 {
		t.Fatal("別人小屋的管家不可使用")
	}

	for _, action := range []string{"tel1", "tel2", "tel3"} {
		owner.MapID, owner.X, owner.Y = 4, 33421, 32822
		e.act(owner, keeperObj, action)
	}
	owner.Lawful = -5000
	handler.HandleNpcTalk(owner.Session, request(keeperObj), e.deps)
	handler.HandleNpcTalk(owner.Session, request(otherObj), e.deps)
	owner.Lawful = 0
	drain(owner.Session)

	// 賣屋：價格過低、價格過高、沒有待售小屋、盟主資格改變
	sell := func(amount int32) {
		owner.PendingSellHouseID = houseID
		e.amount(owner, keeperObj, amount, "agsell")
	}
	sell(99_999)
	owner.PendingSellHouseID = houseID
	e.amount(owner, keeperObj, 500_000, "")
	e.act(owner, keeperObj, "agsell")
	e.amount(owner, keeperObj, 500_000, "agsell 262145")
	if e.auction.GetEntry(houseID) == nil {
		t.Fatal("以封包內的小屋編號也應可上架")
	}
	e.delist()
	owner.ClassType = 1
	sell(500_000)
	owner.ClassType = 0
	clanID := owner.ClanID
	owner.ClanID = 0
	sell(500_000)
	owner.ClanID = clanID
	e.deps.World.Clans.GetClan(clanID).LeaderID = 12345
	sell(500_000)
	e.deps.World.Clans.GetClan(clanID).LeaderID = owner.CharID
	e.deps.World.Clans.GetClan(clanID).HasHouse = 0
	sell(500_000)
	if e.auction.GetEntry(houseID) != nil {
		t.Fatal("資格不符不應上架")
	}
}
