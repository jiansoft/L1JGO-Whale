package system

import (
	"bytes"
	"math"
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

func TestCastleTreasuryAndTax(t *testing.T) {
	db := newFlowDB(t)
	seedFlowChars(t, db, 1, 2)
	deps := newFlowDeps(t)
	deps.ItemCreate = NewItemCreateSystem(deps)
	deps.CastleRepo = persist.NewCastleRepo(db)
	s := NewCastleSystem(deps)

	const castleID, clanID = int32(1), int32(9)
	ci := s.GetCastle(castleID)
	if ci == nil {
		t.Fatal("migrations 應建立城堡資料")
	}
	ci.OwnerClanID, ci.PublicMoney = clanID, 0

	leader, ls := newFlowPlayer(t, deps, 1, "盟主")
	leader.ClanID, leader.ClanRank = clanID, world.ClanRankPrince
	member, ms := newFlowPlayer(t, deps, 2, "成員")
	member.ClanID, member.ClanRank = clanID, world.ClanRankPublic
	give(t, deps, leader, world.AdenaItemID, 1000)
	give(t, deps, member, world.AdenaItemID, 1000)
	stored := func() (int64, int32) {
		reloaded := NewCastleSystem(deps).GetCastle(castleID)
		return reloaded.PublicMoney, reloaded.TaxRate
	}

	s.Deposit(ms, member, castleID, 100) // 一般成員不可操作
	s.Withdraw(ms, member, castleID, 100)
	s.Deposit(ls, leader, castleID, -5)
	s.Deposit(ls, leader, castleID, math.MaxInt32) // 超過持有量
	s.Deposit(ls, leader, 99, 100)
	s.Withdraw(ls, leader, castleID, 100) // 國庫是空的
	if total(member, world.AdenaItemID) != 1000 || total(leader, world.AdenaItemID) != 1000 {
		t.Fatalf("不應有金流 盟主=%d 成員=%d", total(leader, world.AdenaItemID), total(member, world.AdenaItemID))
	}

	drainSkillTestPackets(ls)
	s.Deposit(ls, leader, castleID, 700)
	if hasServerMessage(drainSkillTestPackets(ls), 143) {
		t.Error("存錢時不該說有人給了金幣")
	}
	if money, _ := stored(); money != 700 || total(leader, world.AdenaItemID) != 300 {
		t.Fatalf("存款後 國庫=%d 身上=%d", money, total(leader, world.AdenaItemID))
	}
	s.Withdraw(ls, leader, castleID, math.MaxInt32) // 超過國庫只領得到餘額
	if !slices.ContainsFunc(drainSkillTestPackets(ls), func(pkt []byte) bool {
		return hasServerMessage([][]byte{pkt}, 143) && bytes.Contains(pkt, []byte("$457\x00$4 (700)\x00"))
	}) {
		t.Error("領錢時要說給了多少金幣")
	}
	if money, _ := stored(); money != 0 || total(leader, world.AdenaItemID) != 1000 {
		t.Fatalf("提款後 國庫=%d 身上=%d", money, total(leader, world.AdenaItemID))
	}

	s.SetTaxRate(ms, member, castleID, 40)
	leader.ClanRank = world.ClanRankLeaguePrince // 聯合血盟後的盟主照樣能管理城堡
	for rate, want := range map[int32]int32{5: 10, 99: 50, 30: 30} {
		s.SetTaxRate(ls, leader, castleID, rate)
		if _, got := stored(); got != want || s.GetTaxRate(castleID) != want {
			t.Fatalf("稅率 %d 應為 %d，得到 %d", rate, want, got)
		}
	}

	s.AddPublicMoney(castleID, 500)
	if money, _ := stored(); money != 0 {
		t.Errorf("稅收要等一下才一起寫，資料庫已經有 %d", money)
	}
	for range taxEvery {
		s.TickWar()
	}
	if money, _ := stored(); money != 500 || len(s.taxed) != 0 {
		t.Errorf("過了 %d 個 tick 資料庫應該有 500，卻是 %d", taxEvery, money)
	}
	if s.GetCastle(castleID).PublicMoney != 500 || s.GetCastleByOwnerClan(clanID) == nil || s.GetCastleByOwnerClan(1234) != nil {
		t.Fatal("國庫或城主查詢錯誤")
	}
	var _ handler.CastleManager = s
}
