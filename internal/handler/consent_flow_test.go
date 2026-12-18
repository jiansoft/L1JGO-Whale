package handler_test

// 需要對方同意的操作：不可用偽造封包代替對方同意。

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// clanFixture 建立一個血盟：盟主、一般成員、尚未入盟的路人。
func clanFixture(t *testing.T) (deps *handler.Deps, leader, member, outsider *world.PlayerInfo) {
	t.Helper()
	deps = newServerDeps(t)
	saved := func(name string) *world.PlayerInfo {
		if _, err := deps.AccountRepo.Create(t.Context(), name, "pw-123456", "", ""); err != nil {
			t.Fatal(err)
		}
		row := &persist.CharacterRow{AccountName: name, Name: name, Level: 10}
		if err := deps.CharRepo.Create(t.Context(), row); err != nil {
			t.Fatal(err)
		}
		p, _ := newPlayer(t, deps, row.ID, name)
		p.X = 33000
		return p
	}
	leader, member, outsider = saved("盟主"), saved("盟員"), saved("路人")
	give(t, deps, leader, world.AdenaItemID, 1_000_000)
	leader.ClassType, member.ClassType, outsider.ClassType = 0, 1, 1 // 申請者是王族時，收人的一方要完成 45 級試煉，所以盟員用騎士
	deps.Clan.Create(leader.Session, leader, "王國")
	if leader.ClanID == 0 {
		t.Fatal("建立血盟失敗")
	}
	deps.Clan.JoinResponse(leader.Session, leader, member.CharID, true)
	if member.ClanID != leader.ClanID {
		t.Fatal("盟員加入失敗")
	}
	return deps, leader, member, outsider
}

func TestClanCannotRecruitWithoutRequest(t *testing.T) {
	deps, leader, member, outsider := clanFixture(t)

	// 血盟配對的「許可」：對方沒提出申請
	handler.HandleClanMatching(leader.Session, request(byte(6), outsider.CharID, byte(1)), deps)
	if outsider.ClanID != 0 {
		t.Fatal("沒有申請的人不可被加入血盟")
	}
	// 申請成立，但一般成員無權核准
	handler.HandleClanMatching(outsider.Session, request(byte(5), leader.ClanID), deps)
	handler.HandleClanMatching(member.Session, request(byte(6), outsider.CharID, byte(1)), deps)
	if outsider.ClanID != 0 {
		t.Fatal("一般成員不可核准入盟")
	}
	// 拿其他對話框的暫存資料冒充入盟同意
	leader.PendingYesNoType, leader.PendingYesNoData = 953, outsider.CharID
	handler.HandleAttr(leader.Session, request(uint16(97), byte(1)), deps)
	if outsider.ClanID != 0 {
		t.Fatal("隊伍邀請的回應不可當成入盟同意")
	}
	// 正常流程：盟主核准
	handler.HandleClanMatching(leader.Session, request(byte(6), outsider.CharID, byte(1)), deps)
	if outsider.ClanID != leader.ClanID {
		t.Fatal("盟主核准申請後應加入")
	}
}

// 模擬戰的同意（217）只接受當初詢問的對話框，且提出者要是對方盟主。
func TestSimWarAnswerGoesThroughAttr(t *testing.T) {
	deps, leader, _, outsider := clanFixture(t)
	handler.HandleAttr(leader.Session, request(uint16(217), byte(1)), deps)
	leader.PendingYesNoType, leader.PendingYesNoData = 217, outsider.CharID
	handler.HandleAttr(leader.Session, request(uint16(217), byte(1)), deps)
	if leader.PendingYesNoType != 0 || len(deps.War.GetActiveWars()) != 0 {
		t.Fatal("沒有血盟的提出者不可開戰")
	}
}
