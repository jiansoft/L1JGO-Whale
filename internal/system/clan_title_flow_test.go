package system

// 血盟稱號與盟徽。

import (
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

func TestTitleRulesAndLongTitleStillSaves(t *testing.T) {
	f := newDisconnectFlow(t)
	f.deps.ClanRepo = persist.NewClanRepo(f.db)
	leader := f.saved(t, "盟主")
	member := f.saved(t, "盟員")
	loner := f.saved(t, "路人")
	clan := &world.ClanInfo{ClanID: 5, ClanName: "王國", LeaderID: leader.CharID, LeaderName: leader.Name,
		Members: map[int32]*world.ClanMember{
			leader.CharID: {CharID: leader.CharID, CharName: leader.Name, Rank: world.ClanRankPrince},
			member.CharID: {CharID: member.CharID, CharName: member.Name, Rank: world.ClanRankPublic},
		}}
	f.deps.World.Clans.AddClan(clan)
	leader.ClanID, leader.ClanRank, member.ClanID, member.ClanRank = 5, world.ClanRankPrince, 5, world.ClanRankPublic
	set := func(who *world.PlayerInfo, target, title string) {
		f.deps.Clan.SetTitle(who.Session, who, target, title)
		f.drain()
	}

	loner.Level = 39
	set(loner, loner.Name, "太低")
	loner.Level = 40
	set(loner, loner.Name, "流浪者")
	member.Level = 50
	f.deps.Config.Character.ChangeTitleByOneself = false
	set(member, member.Name, "自封")
	f.deps.Config.Character.ChangeTitleByOneself = true
	member.Level = 39
	set(member, member.Name, "還太早") // 有血盟也要 40 級
	if loner.Title != "流浪者" || member.Title != "" {
		t.Fatalf("路人=%q 盟員=%q", loner.Title, member.Title)
	}
	member.Level = 40
	set(member, member.Name, "自封")
	if member.Title != "自封" {
		t.Fatalf("40 級的盟員應該能替自己設稱號，卻是 %q", member.Title)
	}
	member.Level = 10 // 盟主替他設只要 10 級
	leader.Level = 9
	set(leader, member.Name, "低等盟主")
	leader.Level = 50
	set(member, leader.Name, "以下犯上")
	set(leader, loner.Name, "外人")
	set(leader, member.Name, "親衛隊")
	if member.Title != "親衛隊" || leader.Title != "" || loner.Title != "流浪者" {
		t.Fatalf("盟員=%q 盟主=%q 路人=%q", member.Title, leader.Title, loner.Title)
	}

	// 中英混合的長稱號截斷後仍須是合法字串，否則整個角色存檔會失敗
	set(leader, leader.Name, "a"+strings.Repeat("王", 20))
	if !utf8.ValidString(leader.Title) {
		t.Fatalf("截斷後的稱號不是合法 UTF-8：%q", leader.Title)
	}
	if n := utf8.RuneCountInString(leader.Title); n != 16 {
		t.Errorf("稱號應截成 16 字，實際 %d 字", n)
	}
	if err := f.deps.CharRepo.SaveCharacter(t.Context(), handler.CharacterSaveRow(leader)); err != nil {
		t.Fatalf("存檔失敗：%v", err)
	}
}

func TestUploadEmblem(t *testing.T) {
	f := newDisconnectFlow(t)
	f.deps.ClanRepo = persist.NewClanRepo(f.db)
	leader := f.saved(t, "盟主")
	clanID, err := f.deps.ClanRepo.CreateClan(t.Context(), leader.CharID, leader.Name, "王國", 0)
	if err != nil {
		t.Fatal(err)
	}
	clan := &world.ClanInfo{ClanID: clanID, ClanName: "王國", LeaderID: leader.CharID,
		Members: map[int32]*world.ClanMember{leader.CharID: {CharID: leader.CharID, Rank: world.ClanRankPrince}}}
	f.deps.World.Clans.AddClan(clan)
	t.Chdir(t.TempDir())
	if err := os.Mkdir("emblem", 0o755); err != nil {
		t.Fatal(err)
	}
	upload := func(n int) {
		f.deps.Clan.UploadEmblem(leader.Session, leader, make([]byte, n))
		f.drain()
	}

	upload(384) // 還沒入盟
	leader.ClanID = clanID
	upload(384) // 不是君主
	leader.ClanRank = world.ClanRankPrince
	upload(100) // 資料不足
	if clan.EmblemID != 0 {
		t.Fatal("條件不符不應更新盟徽")
	}
	upload(384)
	if clan.EmblemID == 0 || clan.EmblemStatus != 1 {
		t.Fatalf("盟徽=%d 狀態=%d", clan.EmblemID, clan.EmblemStatus)
	}
	if _, err := os.Stat("emblem/" + itoa(int(clan.EmblemID))); err != nil {
		t.Errorf("盟徽檔案：%v", err)
	}
}

func TestClanTextIsSentInClientEncoding(t *testing.T) {
	f := newDisconnectFlow(t)
	f.deps.ClanRepo = persist.NewClanRepo(f.db)
	leader := f.saved(t, "盟主")
	clanID, err := f.deps.ClanRepo.CreateClan(t.Context(), leader.CharID, leader.Name, "王國", 0)
	if err != nil {
		t.Fatal(err)
	}
	clan := &world.ClanInfo{ClanID: clanID, ClanName: "王國", LeaderID: leader.CharID,
		Members: map[int32]*world.ClanMember{leader.CharID: {CharID: leader.CharID, CharName: leader.Name, Rank: world.ClanRankPrince}}}
	f.deps.World.Clans.AddClan(clan)
	leader.ClanID, leader.ClanRank = clanID, world.ClanRankPrince

	// 公告超過欄位長度：截斷後不可留下半個字
	long := "a" + strings.Repeat("天堂", 300)
	f.deps.Clan.UpdateSettings(leader.Session, leader, 15, long)
	f.deps.Clan.UpdateSettings(leader.Session, leader, 16, "b"+strings.Repeat("備註", 40))
	if !utf8.Valid(clan.Announcement) || !utf8.Valid(clan.Members[leader.CharID].Notes) {
		t.Fatal("存檔的文字應為合法 UTF-8")
	}
	if n := len(packet.EncodeString(string(clan.Announcement))); n > clanAnnounceSize || n < clanAnnounceSize-1 {
		t.Errorf("公告編碼後 %d 位元組", n)
	}
	saved, _, err := f.deps.ClanRepo.LoadAll(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range saved {
		if c.ClanID == clanID {
			found = string(c.Announcement) == string(clan.Announcement)
		}
	}
	if !found {
		t.Error("資料庫中的公告與記憶體不一致")
	}

	// 送給客戶端的欄位必須是 Big5，而且是固定長度
	field := clientTextField(clan.Announcement, clanAnnounceSize)
	want := packet.EncodeString("a天堂")
	if len(field) != clanAnnounceSize || string(field[:len(want)]) != string(want) {
		t.Errorf("公告欄位開頭 % x，應為 % x", field[:len(want)], want)
	}
	// 舊資料可能是截斷到一半的 UTF-8，仍要能正常送出
	broken := append([]byte("公告"), 0xe5, 0xa4)
	if got := clientTextField(broken, 8); string(got[:4]) != string(packet.EncodeString("公告")) || got[4] != 0 {
		t.Errorf("殘缺舊資料轉換為 % x", got)
	}
	// 欄位剩一個位元組時不放半個中文字
	if got := clientTextField([]byte("a天"), 2); got[0] != 'a' || got[1] != 0 {
		t.Errorf("不應切開雙位元組字：% x", got)
	}
	f.deps.Clan.ShowClanInfo(leader.Session, leader)
	f.drain()
}
