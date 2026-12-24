package system

import (
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 不符資格的階級變更一律拒絕，目標的階級不變（不會走到資料庫）。
func TestClanChangeRankRefusals(t *testing.T) {
	w := newFullWorld(t)
	boss := w.player(t, 1, "盟主")
	mate := w.player(t, 2, "盟員")
	outsider := w.player(t, 3, "路人")
	w.inField(t, boss)
	clan := &world.ClanInfo{ClanID: 7, ClanName: "測試盟", LeaderID: 1, Members: map[int32]*world.ClanMember{}}
	w.deps.World.Clans.AddClan(clan)
	sys := NewClanSystem(w.deps)

	try := func(myClan int32, myRank int16, myLevel int16, targetRank int16, rank int16, name string) {
		t.Helper()
		boss.ClanID, boss.ClanRank, boss.Level = myClan, myRank, myLevel
		mate.ClanID, mate.ClanRank, mate.Level = 7, targetRank, 30
		sys.ChangeRank(boss.Session, boss, rank, name)
		w.drain()
		if mate.ClanRank != targetRank {
			t.Errorf("階級不應改變：%d → %d（rank=%d name=%s）", targetRank, mate.ClanRank, rank, name)
		}
	}
	prince, guardian := world.ClanRankPrince, world.ClanRankGuardian
	try(0, prince, 50, 7, 8, mate.Name)          // 自己沒血盟
	try(99, prince, 50, 7, 8, mate.Name)         // 血盟不存在
	try(7, prince, 50, 7, 8, boss.Name)          // 改自己
	try(7, prince, 50, 7, 1, mate.Name)          // 超出範圍
	try(7, prince, 50, 7, 11, mate.Name)         // 超出範圍
	try(7, prince, 50, 7, 3, mate.Name)          // 一般血盟的君主不能授予聯盟階級
	try(7, 7, 50, 7, 8, mate.Name)               // 沒有授階權限
	try(7, prince, 50, 7, 8, "不在線上")             // 目標不在
	try(7, prince, 50, 7, 8, outsider.Name)      // 不同血盟
	try(7, guardian, 50, guardian, 8, mate.Name) // 守護騎士不可改同級
	try(7, prince, 50, 7, guardian, mate.Name)   // 目標未滿 40 級
	try(7, guardian, 50, 7, guardian, mate.Name) // 守護騎士不能授予守護騎士
}

// 每種階級可以授予的階級（Java C_RestartMenu）。
func TestCanGrantRank(t *testing.T) {
	grants := map[int16][]int16{3: {2, 5, 6}, 4: {2, 3, 5, 6}, 6: {2, 5}, 9: {7, 8}, 10: {7, 8, 9}}
	for my := range int16(12) {
		for rank := range int16(12) {
			if got := canGrantRank(my, rank); got != slices.Contains(grants[my], rank) {
				t.Errorf("階級 %d 授予 %d = %v", my, rank, got)
			}
		}
	}
}

func TestRankChangeRefusal(t *testing.T) {
	const prince, knight = 0, 1
	tests := []struct {
		name         string
		myRank       int16
		myLevel      int16
		targetRank   int16
		class, level int16
		rank         int16
		leader       bool
		want         uint16
	}{
		{"盟主的階級不能改", 3, 60, 4, prince, 60, 2, true, 2065},
		{"守護騎士不能動副君主", 9, 60, 3, prince, 60, 7, false, 2065},
		{"聯盟守護騎士不能動守護騎士", 6, 60, 9, knight, 60, 2, false, 2065},
		{"幹部要先降級才能當聯盟守護騎士", 4, 60, 9, knight, 60, 6, false, 2065},
		{"副君主只能是王族", 4, 60, 2, knight, 60, 3, false, 2064},
		{"聯盟守護騎士未滿 25 級", 6, 24, 2, knight, 60, 5, false, 2471},
		{"對象未滿 40 級不能當聯盟守護騎士", 4, 60, 2, knight, 39, 6, false, 2473},
		{"對象未滿 40 級不能當守護騎士", 10, 60, 7, knight, 39, 9, false, 2473},
		{"聯盟守護騎士滿 25 級", 6, 25, 2, knight, 10, 5, false, 0},
		{"授予副君主", 4, 60, 2, prince, 10, 3, false, 0},
		{"君主降守護騎士", 10, 60, 9, knight, 60, 7, false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clan := &world.ClanInfo{LeaderID: 99}
			if tt.leader {
				clan.LeaderID = 2
			}
			by := &world.PlayerInfo{CharID: 1, ClanRank: tt.myRank, Level: tt.myLevel}
			target := &world.PlayerInfo{CharID: 2, ClanRank: tt.targetRank, ClassType: tt.class, Level: tt.level}
			if got := rankChangeRefusal(by, target, clan, tt.rank); got != tt.want {
				t.Errorf("訊息 = %d，應為 %d", got, tt.want)
			}
		})
	}
}
