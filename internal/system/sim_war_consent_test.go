package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
)

// 模擬戰的宣戰、投降、休戰都要對方盟主同意，開打 240 分鐘後自動休戰。
func TestSimWarNeedsEnemyLeaderConsent(t *testing.T) {
	s := newSiege(t)
	s.blue.HasCastle, s.info.OwnerClanID = 0, 0
	a, k := s.attacker, s.keeper
	declare := func() { s.war.DeclareWar(a.Session, a, s.blue.ClanName) }

	// 等級 15 以下不能宣戰
	a.Level = 15
	declare()
	if k.PendingYesNoType != 0 {
		t.Fatal("等級 15 以下不可宣戰")
	}
	a.Level = 60

	// 宣戰只送出詢問，對方拒絕就不開戰
	declare()
	if len(s.war.GetActiveWars()) != 0 || k.PendingYesNoType != int16(msgSimWarDeclare) || k.PendingYesNoData != a.CharID {
		t.Fatalf("宣戰要先詢問對方盟主 pending=%d", k.PendingYesNoType)
	}
	s.war.AnswerSimWar(k, msgSimWarDeclare, a.CharID, false)
	if len(s.war.GetActiveWars()) != 0 {
		t.Fatal("對方拒絕不可開戰")
	}
	// 沒有血盟、找不到提出者都不處理
	s.war.AnswerSimWar(s.player(t, 3, "路人"), msgSimWarDeclare, a.CharID, true)
	s.war.AnswerSimWar(k, msgSimWarDeclare, 99999, true)
	if len(s.war.GetActiveWars()) != 0 {
		t.Fatal("無效的回覆不可開戰")
	}
	s.war.AnswerSimWar(k, msgSimWarDeclare, a.CharID, true)
	if !s.war.IsWar(s.red.ClanName, s.blue.ClanName) {
		t.Fatal("對方同意後開戰")
	}
	s.war.AnswerSimWar(k, msgSimWarDeclare, a.CharID, true) // 已在戰爭中
	declare()                                                // 自己已在戰爭中（234）
	if len(s.war.GetActiveWars()) != 1 {
		t.Fatal("不可重複開戰")
	}

	// 投降與休戰也要對方同意
	s.war.SurrenderWar(a.Session, a, s.blue.ClanName)
	s.war.CeaseWar(a.Session, a, s.blue.ClanName)
	if len(s.war.GetActiveWars()) != 1 || k.PendingYesNoType != int16(msgSimWarCease) {
		t.Fatal("投降、休戰要先詢問")
	}
	s.war.AnswerSimWar(k, msgSimWarSurrender, a.CharID, false)
	s.war.AnswerSimWar(k, msgSimWarCease, a.CharID, false)
	if len(s.war.GetActiveWars()) != 1 {
		t.Fatal("對方拒絕不可結束")
	}
	s.war.AnswerSimWar(k, msgSimWarSurrender, a.CharID, true)
	if len(s.war.GetActiveWars()) != 0 {
		t.Fatal("對方同意投降後結束")
	}
	s.war.AnswerSimWar(k, msgSimWarCease, a.CharID, true) // 已經沒有戰爭

	// 對方已在戰爭中：拒絕；對方盟主不在線上：218
	s.war.wars = []*handler.ActiveWar{{WarType: 2, DefenceClan: s.blue.ClanName, AttackClans: map[string]bool{"別的血盟": true}}}
	k.PendingYesNoType = 0
	declare()
	if k.PendingYesNoType != 0 {
		t.Fatal("對方已在戰爭中要直接拒絕")
	}
	s.war.wars = nil
	s.deps.World.RemovePlayer(k.SessionID)
	k.PendingYesNoType = 0
	declare()
	if k.PendingYesNoType != 0 {
		t.Fatal("對方盟主不在線上不可詢問")
	}
	s.deps.World.AddPlayer(k)

	// 240 分鐘自動休戰
	declare()
	s.war.AnswerSimWar(k, msgSimWarDeclare, a.CharID, true)
	s.war.Update(time.Second)
	if len(s.war.GetActiveWars()) != 1 {
		t.Fatal("未滿 240 分鐘不可結束")
	}
	s.war.expireSimWars(time.Now().Add(simWarDuration))
	if len(s.war.GetActiveWars()) != 0 {
		t.Fatal("240 分鐘後自動休戰")
	}
	_ = s.war.Phase()
}
