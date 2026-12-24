package handler_test

import (
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 登錄與申請寫進資料庫，重開伺服器後還在；寫入失敗時記憶體不變。
func TestClanMatchingPersists(t *testing.T) {
	deps, leader, member, outsider := clanFixture(t)
	db := connectFlowDB(t)
	repo := persist.NewClanMatchingRepo(db)
	op := func(p *world.PlayerInfo, values ...any) [][]byte {
		drain(p.Session)
		handler.HandleClanMatching(p.Session, request(values...), deps)
		return drain(p.Session)
	}
	reload := func() *handler.ClanMatchingManager {
		m := handler.NewClanMatchingManager(repo, zap.NewNop())
		if err := m.Load(t.Context()); err != nil {
			t.Fatal(err)
		}
		return m
	}
	clanID := leader.ClanID

	restore := failOn(t, db, "clan_matching_list", "INSERT")
	op(leader, byte(0), byte(1), "歡迎")
	restore()
	if deps.ClanMatching.GetListing(leader.ClanName) != nil {
		t.Fatal("寫入失敗不可登錄")
	}
	op(leader, byte(0), byte(1), strings.Repeat("歡", 300))
	op(leader, byte(0), byte(2), "一起玩")
	if l := reload().GetListing(leader.ClanName); l == nil || l.Type != 2 || l.Text != "一起玩" {
		t.Fatalf("重開後的登錄：%+v", l)
	}

	restore = failOn(t, db, "clan_matching_apclist", "INSERT")
	op(outsider, byte(5), clanID)
	restore()
	if deps.ClanMatching.HasApplied(clanID, outsider.CharID) {
		t.Fatal("寫入失敗不可申請")
	}
	op(outsider, byte(5), clanID)
	op(outsider, byte(5), clanID) // 重複申請只算一筆
	if got := reload().GetApplies(clanID); len(got) != 1 || got[0].PCObjID != outsider.CharID {
		t.Fatalf("重開後的申請：%+v", got)
	}
	if contains(op(outsider, byte(2)), packet.S_OPCODE_CLANMATCHING, le32(clanID)) {
		t.Error("申請過的血盟不再出現在推薦目錄")
	}
	if !contains(op(outsider, byte(3)), packet.S_OPCODE_CLANMATCHING, append(le32(clanID), 0)) {
		t.Error("已申請目錄要列出血盟")
	}
	op(member, byte(1))
	if deps.ClanMatching.GetListing(leader.ClanName) == nil {
		t.Error("一般成員不可取消登錄")
	}

	// 寫入失敗時取消與拒絕都不生效
	restore = failOn(t, db, "clan_matching_apclist", "DELETE")
	op(outsider, byte(6), clanID, byte(3))
	op(leader, byte(6), outsider.CharID, byte(2))
	restore()
	restore = failOn(t, db, "clan_matching_list", "DELETE")
	op(leader, byte(1))
	restore()
	if !deps.ClanMatching.HasApplied(clanID, outsider.CharID) || deps.ClanMatching.GetListing(leader.ClanName) == nil {
		t.Fatal("寫入失敗時資料要保留")
	}

	op(leader, byte(1))
	if !contains(op(outsider, byte(3)), packet.S_OPCODE_CLANMATCHING, le32(clanID)) {
		t.Error("血盟取消登錄後，已送出的申請仍要看得到")
	}
	deps.ClanMatching.RemoveClan(clanID, leader.ClanName)
	if m := reload(); m.GetListing(leader.ClanName) != nil || len(m.GetApplies(clanID)) != 0 {
		t.Fatal("血盟解散後要清掉登錄與申請")
	}
	if err := handler.NewClanMatchingManager(persist.NewClanMatchingRepo(closedDB(t)), zap.NewNop()).Load(t.Context()); err == nil {
		t.Fatal("資料庫故障應回傳錯誤")
	}
}

// 申請者離線、已有別的血盟或角色已刪除時的處理。
func TestClanMatchingApplicants(t *testing.T) {
	deps, leader, _, outsider := clanFixture(t)
	clanID := leader.ClanID
	op := func(values ...any) [][]byte {
		drain(leader.Session)
		handler.HandleClanMatching(leader.Session, request(values...), deps)
		return drain(leader.Session)
	}
	op(byte(0), byte(0), "")
	row := &persist.CharacterRow{AccountName: "offline", Name: "離線者", Level: 33}
	if _, err := deps.AccountRepo.Create(t.Context(), row.AccountName, "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := deps.CharRepo.Create(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	for id, name := range map[int32]string{row.ID: row.Name, 77777: "已刪除", outsider.CharID: outsider.Name} {
		deps.ClanMatching.AddApply(&persist.ClanApply{PCName: name, PCObjID: id, ClanName: leader.ClanName, ClanID: clanID})
	}

	repo := deps.CharRepo
	deps.CharRepo = persist.NewCharacterRepo(closedDB(t))
	op(byte(4))
	deps.CharRepo = repo
	if len(deps.ClanMatching.GetApplies(clanID)) != 3 {
		t.Fatal("讀取失敗時不可清掉申請")
	}
	if pk := op(byte(4)); !contains(pk, packet.S_OPCODE_CLANMATCHING, le32(row.ID)) || contains(pk, packet.S_OPCODE_CLANMATCHING, le32(77777)) {
		t.Fatal("應列出離線的申請者，並清掉已刪除的角色")
	}
	op(byte(6), row.ID, byte(1))
	if !deps.ClanMatching.HasApplied(clanID, row.ID) {
		t.Fatal("離線者不能加入，申請要保留")
	}

	other := &world.ClanInfo{ClanID: 4321, ClanName: "自創", LeaderID: outsider.CharID, Members: map[int32]*world.ClanMember{outsider.CharID: {CharID: outsider.CharID}}}
	deps.World.Clans.AddClan(other)
	outsider.ClanID = other.ClanID
	op(byte(6), outsider.CharID, byte(1))
	if outsider.ClanID != other.ClanID || deps.World.Clans.GetClan(other.ClanID) == nil || deps.ClanMatching.HasApplied(clanID, outsider.CharID) {
		t.Fatal("已有血盟的人申請作廢，不可變成聯合血盟")
	}

	outsider.ClanID = 0
	deps.ClanMatching.AddApply(&persist.ClanApply{PCName: outsider.Name, PCObjID: outsider.CharID, ClanName: leader.ClanName, ClanID: clanID})
	leader.Cha = 0 // 血盟已滿
	op(byte(6), outsider.CharID, byte(1))
	if outsider.ClanID != 0 || !deps.ClanMatching.HasApplied(clanID, outsider.CharID) {
		t.Fatal("沒有成功加入時申請要保留")
	}

	// 聯合血盟的幹部也能核准，新成員是聯盟一般成員
	leader.Cha = 18
	leader.ClanRank = world.ClanRankLeagueVicePrince
	deps.World.Clans.GetClan(clanID).Members[leader.CharID].Rank = world.ClanRankLeagueVicePrince
	op(byte(6), outsider.CharID, byte(1))
	if outsider.ClanID != clanID || outsider.ClanRank != world.ClanRankLeaguePublic || deps.ClanMatching.HasApplied(clanID, outsider.CharID) {
		t.Fatalf("聯盟副君主核准後 血盟=%d 階級=%d", outsider.ClanID, outsider.ClanRank)
	}
}
