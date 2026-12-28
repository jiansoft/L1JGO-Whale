package system

// 血盟小屋的稅：過期沒繳就收回重新拍賣；資料庫寫不進去時維持原狀，下次再收。

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

func TestUnpaidHouseIsForeclosed(t *testing.T) {
	deps, repo, db := newAuctionFlowDB(t)
	deps.HouseRepo = persist.NewHouseRepo(db)
	ctx := t.Context()
	now := time.Now()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE houses SET tax_deadline = $1`, now.AddDate(1, 0, 0))
	exec(`UPDATE houses SET tax_deadline = $1 WHERE house_id = $2`, now.Add(-time.Hour), flowHouse)
	exec(`INSERT INTO clans (clan_id, clan_name, leader_id, leader_name, has_house) VALUES (7, '欠稅盟', 1, '甲', $1)`, flowHouse)
	clan := &world.ClanInfo{ClanID: 7, ClanName: "欠稅盟", LeaderID: 1, HasHouse: flowHouse, Members: map[int32]*world.ClanMember{}}
	deps.World.Clans.AddClan(clan)
	s := NewAuctionSystem(deps.World, deps, repo)

	settle(s)
	if clan.HasHouse != flowHouse {
		t.Fatal("沒有設定稅期就不收稅")
	}
	deps.Config.Gameplay.HouseTaxInterval = 10
	restore := failOn(t, db, "auction_board", "INSERT")
	settle(s)
	restore()
	if clan.HasHouse != flowHouse || s.GetEntry(flowHouse) != nil {
		t.Fatal("寫入失敗時小屋還是原來的")
	}
	settle(s)
	entry := s.GetEntry(flowHouse)
	if clan.HasHouse != 0 || entry == nil || entry.Price != houseTaxBasePrice || !entry.Deadline.After(now) {
		t.Fatalf("要收回並重新拍賣：血盟的小屋 %d、拍賣 %+v", clan.HasHouse, entry)
	}
	if again := reloaded(deps, repo); again == nil || again.Price != houseTaxBasePrice {
		t.Fatalf("重新開機後拍賣還在 %+v", again)
	}

	// 得標：小屋換手，稅期重新起算
	deps.World.Clans.AddClan(&world.ClanInfo{ClanID: 8, ClanName: "得標盟", LeaderID: 2, Members: map[int32]*world.ClanMember{2: {CharID: 2, CharName: "乙"}}})
	s.transferHouse(ctx, flowHouse, 2)
	var deadline time.Time
	if err := db.Pool.QueryRow(ctx, `SELECT tax_deadline FROM houses WHERE house_id = $1`, flowHouse).Scan(&deadline); err != nil || deadline.Before(now.AddDate(0, 0, 9)) {
		t.Fatalf("新的稅期 %v %v", deadline, err)
	}
	if deps.World.Clans.GetClan(8).HasHouse != flowHouse {
		t.Fatal("小屋要換手")
	}
}

func TestAuctionSurvivesDatabaseOutage(t *testing.T) {
	deps, repo, _ := newAuctionFlowDB(t)
	closed := closedDB(t)
	s := NewAuctionSystem(deps.World, deps, persist.NewAuctionRepo(closed))
	if len(s.entries) != 0 {
		t.Fatal("載入失敗就沒有拍賣")
	}
	deps.HouseRepo, deps.ClanRepo = persist.NewHouseRepo(closed), persist.NewClanRepo(closed)
	deps.Config.Gameplay.HouseTaxInterval = 10
	clan := &world.ClanInfo{ClanID: 8, ClanName: "得標盟", LeaderID: 2, Members: map[int32]*world.ClanMember{2: {CharID: 2, CharName: "乙"}}}
	deps.World.Clans.AddClan(clan)
	s.collectHouseTax(time.Now())
	s.payOwner(t.Context(), 1, "不在線上", 100)
	s.transferHouse(t.Context(), flowHouse, 2)
	if clan.HasHouse != flowHouse {
		t.Fatal("記憶體裡先換手")
	}
	deps.ClanRepo = nil
	s.setClanHouse(t.Context(), clan, 0)
	if clan.HasHouse != 0 {
		t.Fatal("沒有資料庫也要清掉")
	}

	// 出價最多 20 億，超過的不收
	s = NewAuctionSystem(deps.World, deps, repo)
	rich, _ := newFlowPlayer(t, deps, 1, "甲")
	give(t, deps, rich, world.AdenaItemID, 2_000_000_000)
	s.CreateSale(saleEntry(0, "", time.Now().Add(time.Hour)))
	if !s.PlaceBid(rich.Session, rich, flowHouse, 3_000_000_000) || s.GetEntry(flowHouse).Price != 2_000_000_000 {
		t.Fatalf("價格 %d", s.GetEntry(flowHouse).Price)
	}
}
