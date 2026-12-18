package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// 城堡系統：資料庫故障、沒有道具建立器時的提款、攻城開始與結束、王冠與投石車的拒絕條件。
func TestCastleEdges(t *testing.T) {
	w := newFullWorld(t)
	d := w.deps
	d.CastleRepo = persist.NewCastleRepo(closedDB(t))
	d.ClanRepo = persist.NewClanRepo(closedDB(t))
	s := NewCastleSystem(d) // 載入失敗只記錄，不中止
	d.Castle = s
	if s.GetCastle(1) != nil || s.GetTaxRate(1) != 0 || s.IsAnyWarNow() {
		t.Fatal("載入失敗時不應有城堡狀態")
	}
	castleDB := newFlowDB(t)
	seedFlowChars(t, castleDB, 1, 2)
	d.CastleRepo = persist.NewCastleRepo(castleDB)
	d.ClanRepo = persist.NewClanRepo(closedDB(t))
	d.World.Clans.AddClan(&world.ClanInfo{ClanID: 9, ClanName: "守城", HasCastle: 1, LeaderID: 1, Members: map[int32]*world.ClanMember{}})
	s = NewCastleSystem(d)
	d.Castle = s
	ci := s.GetCastle(1)
	if ci == nil || ci.OwnerClanID != 9 {
		t.Fatalf("應由血盟資料找回城主：%+v", ci)
	}

	p := w.player(t, 1, "城主")
	p.ClanID, p.ClanRank, p.ClassType = 9, world.ClanRankPrince, 0
	w.inField(t, p)

	// 沒有道具建立器時，提款仍要進背包且公庫扣款
	creator := d.ItemCreate
	d.ItemCreate = nil
	ci.PublicMoney = 5000
	s.Withdraw(p.Session, p, 1, 1200)
	if total(p, world.AdenaItemID) != 1200 || ci.PublicMoney != 3800 {
		t.Fatalf("提款：身上=%d 公庫=%d", total(p, world.AdenaItemID), ci.PublicMoney)
	}
	s.distributeWarGifts(1, ci) // 沒有建立器不發禮物
	d.ItemCreate = creator
	s.SetTaxRate(p.Session, p, 2, 20) // 別人的城
	s.AddPublicMoney(99, 100)
	d.CastleRepo = persist.NewCastleRepo(closedDB(t))
	s.AddPublicMoney(1, 100) // 寫入失敗只記錄
	d.CastleRepo = nil

	// 攻城戰開始：非城盟玩家傳出城；結束：下一場排在 7 天後
	cfg := d.Castles.Get(1)
	outsider := w.player(t, 2, "外人")
	d.World.UpdatePosition(outsider.SessionID, cfg.WarArea.X1+2, cfg.WarArea.Y1+2, cfg.WarArea.Map, 0)
	outsider.X, outsider.Y, outsider.MapID = cfg.WarArea.X1+2, cfg.WarArea.Y1+2, cfg.WarArea.Map
	war := ci.WarTime
	s.startWar(1, ci)
	if !ci.IsWar || !s.IsAnyWarNow() || s.CheckInWarArea(1, outsider.X, outsider.Y, outsider.MapID) {
		t.Fatalf("攻城開始後外人應被傳出：%d,%d", outsider.X, outsider.Y)
	}

	// 王冠：任何條件不符都不轉移
	crown := &world.NpcInfo{ID: 900, NpcID: 81125, Impl: "L1Crown", X: cfg.WarArea.X1 + 3, Y: cfg.WarArea.Y1 + 3, MapID: cfg.WarArea.Map, HP: 1}
	d.World.Clans.AddClan(&world.ClanInfo{ClanID: 10, ClanName: "攻方", LeaderID: 2, Members: map[int32]*world.ClanMember{}})
	click := func(step string) {
		t.Helper()
		s.HandleCrownClick(outsider.Session, outsider, crown)
		if ci.OwnerClanID != 9 {
			t.Fatalf("%s：城主不應改變", step)
		}
	}
	click("無盟")
	outsider.ClanID, outsider.ClassType = 10, 1
	click("非王族")
	outsider.ClassType = 0
	d.World.Clans.GetClan(10).LeaderID = 5
	click("非盟主")
	d.World.Clans.GetClan(10).LeaderID = 2
	d.World.Clans.GetClan(10).HasCastle = 2
	click("已有城堡")
	d.World.Clans.GetClan(10).HasCastle = 0
	click("太遠")
	outsider.X, outsider.Y, outsider.MapID = crown.X, crown.Y+1, crown.MapID
	far := &world.NpcInfo{ID: 901, NpcID: 81125, X: 10, Y: 10, MapID: 0}
	outsider.X, outsider.Y, outsider.MapID = far.X, far.Y, far.MapID
	s.HandleCrownClick(outsider.Session, outsider, far)

	// 投石車：戰爭中、有血盟才能攻擊
	catapult := &world.NpcInfo{ID: 902, X: cfg.WarArea.X1 + 3, Y: cfg.WarArea.Y1 + 3, MapID: cfg.WarArea.Map}
	outsider.ClanID = 0
	if s.CanDamageCatapult(outsider, catapult) || s.CanDamageCatapult(outsider, far) || s.isOwner(outsider, 1) || s.isOwner(p, 99) {
		t.Fatal("無盟或區外不可攻擊投石車")
	}

	s.endWar(1, ci)
	if ci.IsWar || ci.WarTime.Sub(war) != 4*24*time.Hour {
		t.Fatalf("結束後 IsWar=%v 下次=%v", ci.IsWar, ci.WarTime.Sub(war))
	}
	if s.CanDamageCatapult(outsider, catapult) {
		t.Fatal("非戰爭期間不可攻擊投石車")
	}

	// 轉移主權：舊盟失去、新盟取得
	s.TransferCastle(99, 10)
	s.TransferCastle(1, 10)
	if ci.OwnerClanID != 10 || d.World.Clans.GetClan(9).HasCastle != 0 || d.World.Clans.GetClan(10).HasCastle != 1 {
		t.Fatalf("轉移後 owner=%d", ci.OwnerClanID)
	}
	s.TransferCastle(1, 0)
	if ci.OwnerClanID != 0 || d.World.Clans.GetClan(10).HasCastle != 0 {
		t.Fatal("撤銷主權失敗")
	}
	s.distributeWarGifts(1, ci)
}

// 攻城時間與間隔照設定；錯過的攻城戰從現在起重排，不會永遠卡住。
func TestCastleWarScheduleConfigAndExpired(t *testing.T) {
	w := newFullWorld(t)
	d := w.deps
	d.CastleRepo = nil
	s := NewCastleSystem(d)
	if s.warDuration() != 2*time.Hour || s.warInterval() != 4*24*time.Hour {
		t.Fatalf("預設 %v / %v", s.warDuration(), s.warInterval())
	}
	d.Config.Gameplay.WarTime, d.Config.Gameplay.WarInterval = 30*time.Minute, 48*time.Hour
	if s.warDuration() != 30*time.Minute || s.warInterval() != 48*time.Hour {
		t.Fatal("要使用設定值")
	}
	ci := &handler.CastleInfo{CastleID: 1, WarTime: time.Now().Add(-10 * 24 * time.Hour)}
	s.castles = map[int32]*handler.CastleInfo{1: ci}
	s.warEnd = map[int32]time.Time{1: ci.WarTime.Add(time.Hour)}
	s.TickWar()
	if ci.IsWar || time.Until(ci.WarTime) < 47*time.Hour || s.warEnd[1].Sub(ci.WarTime) != 30*time.Minute {
		t.Fatalf("錯過的攻城戰要重排：下次=%v 結束=%v", ci.WarTime, s.warEnd[1])
	}

	d.CastleRepo = persist.NewCastleRepo(closedDB(t))
	ci.WarTime = time.Now().Add(-10 * 24 * time.Hour)
	s.warEnd[1] = ci.WarTime.Add(time.Hour)
	s.TickWar() // 寫入失敗只記錄
	if time.Until(ci.WarTime) < 47*time.Hour {
		t.Fatal("寫入失敗仍要更新記憶體排程")
	}
	d.Config = nil
	if s.warDuration() != 2*time.Hour || s.warInterval() != 4*24*time.Hour {
		t.Fatal("沒有設定時用預設")
	}
}
