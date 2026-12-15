package system

import (
	"os"
	"testing"

	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// 資料庫故障時，血盟操作不可改動記憶體中的血盟與角色金幣；權限不足的操作一律無效。
func TestClanOperationsKeepStateWhenDatabaseFails(t *testing.T) {
	w := newFullWorld(t)
	db := closedDB(t)
	w.deps.ClanRepo = persist.NewClanRepo(db)
	boss := w.player(t, 1, "盟主")
	mate := w.player(t, 2, "盟員")
	other := w.player(t, 3, "路人")
	w.inField(t, boss)
	sys := NewClanSystem(w.deps)
	t.Chdir(t.TempDir())

	// 建盟失敗不扣金幣
	boss.ClassType = 0
	give(t, w.deps, boss, world.AdenaItemID, 100000)
	sys.Create(boss.Session, boss, "新盟")
	if boss.ClanID != 0 || total(boss, world.AdenaItemID) != 100000 {
		t.Fatalf("建盟失敗後 ClanID=%d 金幣=%d", boss.ClanID, total(boss, world.AdenaItemID))
	}

	clan := &world.ClanInfo{ClanID: 7, ClanName: "測試盟", LeaderID: boss.CharID, LeaderName: boss.Name,
		Members: map[int32]*world.ClanMember{}}
	for _, m := range []*world.PlayerInfo{boss, mate} {
		clan.Members[m.CharID] = &world.ClanMember{CharID: m.CharID, CharName: m.Name, Rank: world.ClanRankPublic}
		m.ClanID, m.ClanName, m.ClanRank = 7, clan.ClanName, world.ClanRankPublic
	}
	boss.ClanRank, boss.Level, mate.Level = world.ClanRankPrince, 60, 60
	w.deps.World.Clans.AddClan(clan)
	intact := func(step string) {
		t.Helper()
		if w.deps.World.Clans.GetClan(7) == nil || len(clan.Members) != 2 || mate.ClanID != 7 || boss.ClanID != 7 {
			t.Fatalf("%s 後血盟狀態改變：成員=%d mate=%d boss=%d", step, len(clan.Members), mate.ClanID, boss.ClanID)
		}
		w.drain()
	}

	sys.UpdateSettings(boss.Session, boss, 15, "公告")
	sys.UpdateSettings(boss.Session, boss, 16, "備註")
	if clan.Announcement != nil && len(clan.Announcement) > 0 && clan.Announcement[0] != 0 {
		t.Error("公告寫入失敗時不可更新記憶體")
	}
	intact("更新設定")
	sys.UpdateSettings(mate.Session, mate, 15, "越權")
	sys.ChangeRank(boss.Session, boss, 8, mate.Name)
	intact("變更階級")
	if mate.ClanRank != world.ClanRankPublic {
		t.Error("階級寫入失敗時不可變更")
	}
	sys.BanMember(mate.Session, mate, boss.Name) // 非盟主
	sys.BanMember(boss.Session, boss, boss.Name) // 不能驅逐自己
	sys.BanMember(boss.Session, boss, mate.Name)
	intact("驅逐")
	sys.BanMember(boss.Session, boss, "不存在的人")
	intact("驅逐離線成員")
	sys.Leave(mate.Session, mate, clan.ClanName)
	intact("退出")
	sys.Leave(boss.Session, boss, clan.ClanName)
	intact("解散")
	sys.ShowClanInfo(other.Session, other)

	other.ClanID = 99 // 指向不存在的血盟
	sys.UpdateSettings(other.Session, other, 15, "x")
	sys.BanMember(other.Session, other, mate.Name)
	sys.UploadEmblem(other.Session, other, make([]byte, 400))
	other.ClanID = 0

	// 加入血盟時資料庫失敗
	sys.JoinResponse(boss.Session, boss, other.CharID, false)
	sys.JoinResponse(boss.Session, boss, 424242, true)
	sys.JoinResponse(boss.Session, boss, other.CharID, true)
	if other.ClanID != 0 || len(clan.Members) != 2 {
		t.Fatal("加入失敗時不可成為成員")
	}
	sys.JoinResponse(boss.Session, boss, mate.CharID, true) // 已在血盟中

	// 稱號：等級與權限限制
	title := func(by *world.PlayerInfo, target, text string) { sys.SetTitle(by.Session, by, target, text); w.drain() }
	boss.Level = 5
	title(boss, boss.Name, "低等盟主")
	title(boss, mate.Name, "低等盟主授予")
	boss.Level = 60
	title(boss, "不存在", "x")
	title(boss, other.Name, "別盟")
	mate.Level = 5
	title(boss, mate.Name, "太低")
	title(mate, boss.Name, "越權")
	title(other, mate.Name, "無盟")
	if boss.Title != "" || mate.Title != "" || other.Title != "" {
		t.Errorf("不應設定任何稱號：%q %q %q", boss.Title, mate.Title, other.Title)
	}

	// 盟徽：沒有目錄時寫檔失敗；寫檔成功但資料庫失敗
	emblem := make([]byte, 400)
	sys.UploadEmblem(boss.Session, boss, emblem[:10])
	sys.UploadEmblem(boss.Session, boss, emblem)
	if err := os.Mkdir("emblem", 0o700); err != nil {
		t.Fatal(err)
	}
	sys.UploadEmblem(boss.Session, boss, emblem)
	if clan.EmblemID != 0 {
		t.Error("盟徽寫入資料庫失敗時不可更新")
	}
	if err := os.WriteFile("emblem/5", emblem, 0o600); err != nil {
		t.Fatal(err)
	}
	drainSkillTestPackets(boss.Session)
	sys.DownloadEmblem(boss.Session, 5)
	if len(drainSkillTestPackets(boss.Session)) == 0 {
		t.Error("應送出盟徽資料")
	}
}
