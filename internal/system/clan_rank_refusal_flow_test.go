package system

import (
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
	try(7, prince, 50, 7, 3, mate.Name)          // 聯盟階級未實作
	try(7, 7, 50, 7, 8, mate.Name)               // 沒有授階權限
	try(7, prince, 50, 7, 8, "不在線上")             // 目標不在
	try(7, prince, 50, 7, 8, outsider.Name)      // 不同血盟
	try(7, guardian, 50, guardian, 8, mate.Name) // 守護騎士不可改同級
	try(7, prince, 50, 7, guardian, mate.Name)   // 目標未滿 40 級
	try(7, guardian, 30, 7, guardian, mate.Name) // 自己未滿 40 級
}
