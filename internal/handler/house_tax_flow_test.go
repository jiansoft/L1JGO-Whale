package handler_test

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

func (e *estate) taxDeadline(t *testing.T) time.Time {
	t.Helper()
	for _, h := range must[[]persist.HouseState](t)(e.deps.HouseRepo.LoadAll(t.Context())) {
		if h.HouseID == houseID {
			return h.TaxDeadline.Local()
		}
	}
	t.Fatal("沒有這間小屋")
	return time.Time{}
}

func (e *estate) setTaxDeadline(t *testing.T, at time.Time) {
	t.Helper()
	if err := e.deps.HouseRepo.UpdateTaxDeadline(t.Context(), houseID, at); err != nil {
		t.Fatal(err)
	}
}

func TestPayHouseTax(t *testing.T) {
	e := newEstate(t)
	lord := e.lord(t, 1, "屋主", houseID, 5000)
	stranger := e.lord(t, 2, "路人", 0, 5000)
	db := connectFlowDB(t)
	const day = 24 * time.Hour
	pay := func(p *world.PlayerInfo) bool {
		handler.HandleNpcAction(p.Session, request(keeperObj, "payfee"), e.deps)
		return contains(drain(p.Session), packet.S_OPCODE_HYPERTEXT, []byte("agpayfee"))
	}

	e.setTaxDeadline(t, time.Now().Add(6*day))
	before := e.taxDeadline(t)
	if !pay(lord) || adena(lord) != 5000 || !e.taxDeadline(t).Equal(before) {
		t.Fatal("期限還有一半以上時不必繳稅")
	}

	e.setTaxDeadline(t, time.Now().Add(2*day))
	want := e.taxDeadline(t).Add(10 * day).Truncate(time.Hour)
	if pay(stranger) || adena(stranger) != 5000 {
		t.Fatal("別人的小屋不能繳稅")
	}
	if !pay(lord) || adena(lord) != 3000 || !e.taxDeadline(t).Equal(want) {
		t.Fatalf("應扣 2000 並延長 10 天：金幣 %d 期限 %v，預期 %v", adena(lord), e.taxDeadline(t), want)
	}

	e.setTaxDeadline(t, time.Now().Add(-day))
	pay(lord)
	if adena(lord) != 1000 {
		t.Fatalf("過期後尚未收回前仍可繳稅，金幣 %d", adena(lord))
	}
	e.setTaxDeadline(t, time.Now().Add(-day))
	if pay(lord) || adena(lord) != 1000 {
		t.Fatal("金幣不足不可繳稅")
	}

	// 查詢稅金：屋主看到實際期限，其他人看到預設值
	due := time.Date(time.Now().Year()+1, 11, 23, 17, 0, 0, 0, time.Local)
	e.setTaxDeadline(t, due)
	handler.HandleNpcAction(lord.Session, request(keeperObj, "pay"), e.deps)
	if !contains(drain(lord.Session), packet.S_OPCODE_HYPERTEXT, []byte("11\x0023\x0017\x00")) {
		t.Fatal("應顯示繳稅期限")
	}
	e.act(stranger, keeperObj, "pay")

	// 資料庫故障或未載入時不扣款
	give(t, e.deps, lord, world.AdenaItemID, 9000)
	e.setTaxDeadline(t, time.Now())
	repo, gold := e.deps.HouseRepo, adena(lord)
	restore := failOn(t, db, "houses", "UPDATE")
	pay(lord)
	restore()
	for _, broken := range []*persist.HouseRepo{nil, persist.NewHouseRepo(closedDB(t))} {
		e.deps.HouseRepo = broken
		pay(lord)
	}
	e.deps.HouseRepo = repo
	if adena(lord) != gold {
		t.Fatalf("寫入失敗不可扣款 %d→%d", gold, adena(lord))
	}
}

// 欠稅的小屋收回重新拍賣，得標者從得標起重新計算稅期。
func TestUnpaidHouseIsForeclosed(t *testing.T) {
	e := newEstate(t)
	debtor := e.lord(t, 1, "屋主", houseID, 0)
	buyer := e.lord(t, 2, "買家", 0, 1_000_000)
	db := connectFlowDB(t)
	e.delist()
	if e.house(debtor) != houseID {
		t.Fatal("稅期未到不可收回")
	}
	if err := e.deps.HouseRepo.UpdateBasement(t.Context(), houseID, true); err != nil {
		t.Fatal(err)
	}
	e.setTaxDeadline(t, time.Now().Add(-time.Hour))
	round := func() {
		for range 1500 {
			e.auction.Update(0)
		}
	}

	e.deps.Config.Gameplay.HouseTaxInterval = 0
	round()
	e.deps.Config.Gameplay.HouseTaxInterval = 10
	restore := failOn(t, db, "auction_board", "INSERT")
	round()
	restore()
	restore = failOn(t, db, "houses", "UPDATE")
	round()
	restore()
	repo := e.deps.HouseRepo
	e.deps.HouseRepo = persist.NewHouseRepo(closedDB(t))
	round()
	e.deps.HouseRepo = repo
	if e.house(debtor) != houseID || e.auction.GetEntry(houseID) != nil {
		t.Fatal("不收稅或寫入失敗時不可收回")
	}

	round()
	entry := e.auction.GetEntry(houseID)
	if e.house(debtor) != 0 || entry == nil || entry.OldOwnerID != 0 || entry.Price != 100_000 {
		t.Fatalf("應收回並以底價拍賣：%+v", entry)
	}
	if !e.taxDeadline(t).After(entry.Deadline) {
		t.Fatal("拍賣期間不可再次到期")
	}
	if !e.auction.PlaceBid(buyer.Session, buyer, houseID, 200_000) {
		t.Fatal("出價失敗")
	}
	entry.Deadline = time.Now().Add(-time.Minute)
	round()
	if left := time.Until(e.taxDeadline(t)); e.house(buyer) != houseID || left < 9*24*time.Hour || left > 10*24*time.Hour {
		t.Fatalf("得標後稅期應為 10 天，剩 %v", left)
	}
	for _, h := range must[[]persist.HouseState](t)(e.deps.HouseRepo.LoadAll(t.Context())) {
		if h.HouseID == houseID && h.IsPurchaseBasement {
			t.Fatal("收回後地下室要重新購買")
		}
	}
}

func TestExpelHouseGuests(t *testing.T) {
	e := newEstate(t)
	lord := e.lord(t, 1, "屋主", houseID, 0)
	stranger := e.lord(t, 2, "路人", 0, 0)
	member, _ := newPlayer(t, e.deps, 3, "盟員")
	guest, _ := newPlayer(t, e.deps, 4, "訪客")
	member.ClanID = lord.ClanID
	house := e.deps.Houses.Get(houseID)
	for _, p := range []*world.PlayerInfo{member, guest} {
		e.deps.World.UpdatePosition(p.SessionID, house.X1+1, house.Y1+1, house.MapID, 0)
	}
	inside := func(p *world.PlayerInfo) bool { return house.IsInBounds(p.X, p.Y, p.MapID) }
	e.act(stranger, keeperObj, "expel")
	if !inside(member) || !inside(guest) {
		t.Fatal("外人不可使用")
	}
	e.act(lord, keeperObj, "expel")
	if !inside(member) || inside(guest) {
		t.Fatalf("應只趕走外人，訪客在 (%d,%d)", guest.X, guest.Y)
	}
}
