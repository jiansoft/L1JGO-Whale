package system

import (
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/world"
)

const kentX, kentY int32 = 33100, 32760 // 肯特城外、攻城戰的範圍內

func TestDeclareWarFailureReasons(t *testing.T) {
	s := newSiege(t)
	declare := func(want uint16) {
		t.Helper()
		s.drain()
		s.war.DeclareWar(s.attacker.Session, s.attacker, s.blue.ClanName)
		if got := drainSkillTestPackets(s.attacker.Session); want != 0 && !hasServerMessage(got, want) || (want == 0) != (len(s.war.GetActiveWars()) == 1) {
			t.Errorf("應收到訊息 %d，進行中的戰爭 %d 場", want, len(s.war.GetActiveWars()))
		}
	}
	declare(msgWarNotNow)
	s.info.IsWar = true
	s.attacker.Level = 24
	declare(msgWarLevelTooLow)
	s.attacker.Level = 25
	member := s.player(t, 3, "盟員")
	s.deps.World.Clans.AddMember(s.red.ClanID, &world.ClanMember{CharID: member.CharID, CharName: member.Name})
	member.X, member.Y, member.MapID = kentX, kentY, sweepMap
	declare(msgWarMemberIn)
	member.X, member.Y, member.MapID = 32600, 32800, 0
	declare(0)
	s.war.DeclareWar(s.attacker.Session, s.attacker, s.blue.ClanName)
	if !hasServerMessage(drainSkillTestPackets(s.attacker.Session), msgWarAlready) {
		t.Error("已經在打的不能再宣戰一次")
	}
}

// 攻方盟主倒下，那一盟的攻城戰就結束；其他人倒下沒有影響。
func TestAttackingLeaderDeathEndsHisWar(t *testing.T) {
	s := newSiege(t)
	s.info.IsWar = true
	s.war.DeclareWar(s.attacker.Session, s.attacker, s.blue.ClanName)
	war := s.war.GetActiveWars()[0]
	war.AttackClans["第三盟"] = true
	member := s.player(t, 3, "盟員")
	member.ClanID = s.red.ClanID
	for _, p := range []*world.PlayerInfo{member, s.keeper} {
		s.deps.Death.KillPlayer(p, "測試")
	}
	if !war.AttackClans[s.red.ClanName] {
		t.Fatal("攻方盟主還沒倒下")
	}
	s.deps.Death.KillPlayer(s.attacker, "測試")
	if war.AttackClans[s.red.ClanName] || len(s.war.GetActiveWars()) != 1 {
		t.Fatalf("只有盟主倒下的那一盟退出：%v", war.AttackClans)
	}
	delete(war.AttackClans, "第三盟")
	war.AttackClans[s.red.ClanName] = true
	s.war.LeaderDied(s.attacker)
	if len(s.war.GetActiveWars()) != 0 {
		t.Error("沒有攻方了，戰爭應該結束")
	}
}

func TestLoginInsideBesiegedCastle(t *testing.T) {
	s := newSiege(t)
	exits := func(clanID, x int32) bool {
		ex, ey, em, ok := s.castle.LoginExit(clanID, x, kentY, sweepMap)
		if ok && s.castle.CheckInWarArea(1, ex, ey, em) {
			t.Errorf("換的地方 (%d,%d,%d) 還在城堡範圍內", ex, ey, em)
		}
		return ok
	}
	if exits(s.red.ClanID, kentX) {
		t.Error("沒有攻城時不用換地方")
	}
	s.info.IsWar = true
	got := []bool{exits(s.red.ClanID, kentX), exits(0, kentX), exits(s.blue.ClanID, kentX), exits(s.red.ClanID, sweepX)}
	if !slices.Equal(got, []bool{true, true, false, false}) {
		t.Errorf("攻方、沒有血盟、城主血盟、在城外的人要不要換地方：%v", got)
	}
	s.deps.Castles = nil
	if exits(0, kentX) {
		t.Error("沒有城堡資料時不換地方")
	}
}
