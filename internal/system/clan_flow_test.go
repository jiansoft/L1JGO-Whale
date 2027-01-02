package system

import (
	"context"
	"os"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

type clanFlow struct {
	s    *ClanSystem
	deps *handler.Deps
	db   *persist.DB
}

func newClanFlow(t *testing.T) *clanFlow {
	t.Helper()
	db := newFlowDB(t)
	deps := newFlowDeps(t)
	deps.ClanRepo = persist.NewClanRepo(db)
	deps.CharRepo = persist.NewCharacterRepo(db)
	deps.WarehouseRepo = persist.NewWarehouseRepo(db)
	return &clanFlow{NewClanSystem(deps), deps, db}
}

// member 建立資料庫角色並讓它上線；classType 0 是王族。
func (f *clanFlow) member(t *testing.T, name string, classType int16) (*world.PlayerInfo, *l1net.Session) {
	t.Helper()
	row := offlineChar(t, f.deps, f.db, name)
	p, sess := newFlowPlayer(t, f.deps, row.ID, name)
	p.ClassType, p.Level, p.Cha = classType, 50, 10
	p.X, p.Y = 33000, 33000
	f.deps.World.UpdatePosition(p.SessionID, 33000, 33000, 4, 0)
	return p, sess
}

// saved 回傳資料庫中的血盟：名稱 → 成員角色 ID → 階級。
func (f *clanFlow) saved(t *testing.T) map[string]map[int32]int16 {
	t.Helper()
	clans, members, err := f.deps.ClanRepo.LoadAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	names := map[int32]string{}
	out := map[string]map[int32]int16{}
	for _, c := range clans {
		names[c.ClanID] = c.ClanName
		out[c.ClanName] = map[int32]int16{}
	}
	for _, m := range members {
		out[names[m.ClanID]][m.CharID] = m.Rank
	}
	return out
}

// found 讓王族建立血盟。
func (f *clanFlow) found(t *testing.T, leader *world.PlayerInfo, sess *l1net.Session, name string) *world.ClanInfo {
	t.Helper()
	give(t, f.deps, leader, world.AdenaItemID, clanCreateCost)
	f.s.Create(sess, leader, name)
	clan := f.deps.World.Clans.GetClan(leader.ClanID)
	if clan == nil {
		t.Fatal("建立血盟失敗")
	}
	return clan
}

func TestClanCreateRequirements(t *testing.T) {
	f := newClanFlow(t)
	prince, sp := f.member(t, "王子", 0)
	knight, sk := f.member(t, "騎士", 1)
	give(t, f.deps, knight, world.AdenaItemID, clanCreateCost)

	f.s.Create(sp, prince, "")
	f.s.Create(sk, knight, "騎士團") // 非王族
	f.s.Create(sp, prince, "王國")  // 金幣不足
	if len(f.saved(t)) != 0 || total(knight, world.AdenaItemID) != clanCreateCost {
		t.Fatalf("不合格不可建盟 %v", f.saved(t))
	}

	give(t, f.deps, prince, world.AdenaItemID, clanCreateCost+5)
	f.s.Create(sp, prince, "王國")
	if total(prince, world.AdenaItemID) != 5 || prince.ClanRank != world.ClanRankPrince || f.saved(t)["王國"][prince.CharID] != world.ClanRankPrince {
		t.Fatalf("金=%d 資料庫=%v", total(prince, world.AdenaItemID), f.saved(t))
	}
	other, so := f.member(t, "公主", 0)
	give(t, f.deps, other, world.AdenaItemID, clanCreateCost)
	f.s.Create(so, other, "王國")   // 名稱重複
	f.s.Create(sp, prince, "第二個") // 已有血盟
	if len(f.saved(t)) != 1 || total(other, world.AdenaItemID) != clanCreateCost {
		t.Fatalf("資料庫=%v", f.saved(t))
	}
}

func TestClanJoinRankTitleBanAndLeave(t *testing.T) {
	f := newClanFlow(t)
	leader, sl := f.member(t, "王子", 0)
	a, sa := f.member(t, "甲", 1)
	b, sb := f.member(t, "乙", 1)

	f.s.JoinRequest(sa, a) // 附近沒有盟主
	clan := f.found(t, leader, sl, "王國")
	f.s.JoinRequest(sa, a)
	if leader.PendingYesNoType != 97 || leader.PendingYesNoData != a.CharID {
		t.Fatalf("應詢問盟主 type=%d data=%d", leader.PendingYesNoType, leader.PendingYesNoData)
	}
	f.s.JoinResponse(sl, leader, a.CharID, false)
	f.s.JoinResponse(sl, leader, 999999, true)
	if a.ClanID != 0 {
		t.Fatal("拒絕後不可入盟")
	}
	f.s.JoinResponse(sl, leader, a.CharID, true)
	f.s.JoinResponse(sl, leader, a.CharID, true) // 重複回應
	f.s.JoinRequest(sa, a)                       // 已在盟內
	f.s.JoinRequest(sb, b)
	f.s.JoinResponse(sl, leader, b.CharID, true)
	if got := f.saved(t)["王國"]; len(got) != 3 || got[a.CharID] != world.ClanRankPublic || len(clan.Members) != 3 {
		t.Fatalf("資料庫=%v", got)
	}

	// 階級
	f.s.ChangeRank(sa, a, 8, "乙")        // 一般成員無權
	f.s.ChangeRank(sl, leader, 8, "王子")  // 不可改自己
	f.s.ChangeRank(sl, leader, 11, "乙")  // 超出範圍
	f.s.ChangeRank(sl, leader, 3, "乙")   // 一般血盟的君主不能授予聯盟階級
	f.s.ChangeRank(sl, leader, 9, "不存在") // 不在線上
	f.s.ChangeRank(sl, leader, 9, "甲")
	f.s.ChangeRank(sa, a, 9, "乙") // 守護騎士不能任命守護騎士
	f.s.ChangeRank(sa, a, 8, "乙")
	if got := f.saved(t)["王國"]; got[a.CharID] != world.ClanRankGuardian || got[b.CharID] != 8 || b.ClanRank != 8 {
		t.Fatalf("階級=%v", got)
	}

	// 稱號、公告、備註
	f.s.SetTitle(sl, leader, "王子", "盟主")
	f.s.SetTitle(sl, leader, "甲", "護衛")
	f.s.SetTitle(sa, a, "乙", "不可")
	if leader.Title != "盟主" || a.Title != "護衛" || b.Title == "不可" {
		t.Fatalf("稱號 王子=%q 甲=%q 乙=%q", leader.Title, a.Title, b.Title)
	}
	f.s.UpdateSettings(sa, a, 15, "非盟主公告")
	f.s.UpdateSettings(sl, leader, 15, "公告")
	f.s.UpdateSettings(sa, a, 16, "備註")
	rows, _, err := f.deps.ClanRepo.LoadAll(context.Background())
	if err != nil || string(rows[0].Announcement) != "公告" || string(clan.Members[a.CharID].Notes) != "備註" {
		t.Fatalf("公告=%q err=%v", rows[0].Announcement, err)
	}
	f.s.ShowClanInfo(sl, leader)
	outsider, so := f.member(t, "路人", 1)
	f.s.ShowClanInfo(so, outsider)

	// 驅逐與退盟
	f.s.BanMember(sa, a, "乙")       // 非盟主
	f.s.BanMember(sl, leader, "")   // 空名稱
	f.s.BanMember(sl, leader, "王子") // 自己
	f.s.BanMember(sl, leader, "路人") // 不在盟內
	f.s.BanMember(sl, leader, "查無此人")
	if len(f.saved(t)["王國"]) != 3 {
		t.Fatalf("成員=%v", f.saved(t))
	}
	f.s.BanMember(sl, leader, "乙")
	f.deps.World.RemovePlayer(a.SessionID) // 甲離線後被驅逐
	f.s.BanMember(sl, leader, "甲")
	if got := f.saved(t)["王國"]; len(got) != 1 || b.ClanID != 0 || len(clan.Members) != 1 {
		t.Fatalf("驅逐後=%v", got)
	}

	f.s.JoinRequest(sb, b)
	f.s.JoinResponse(sl, leader, b.CharID, true)
	clan.WarehouseUsingCharID = b.CharID
	f.s.Leave(sb, b, "王國")
	if b.ClanID != 0 || clan.WarehouseUsingCharID != 0 || len(f.saved(t)["王國"]) != 1 {
		t.Fatalf("退盟後 鎖=%d 資料庫=%v", clan.WarehouseUsingCharID, f.saved(t))
	}
	f.s.Leave(so, outsider, "王國") // 不在盟內
}

func TestClanDissolve(t *testing.T) {
	f := newClanFlow(t)
	leader, sl := f.member(t, "王子", 0)
	a, sa := f.member(t, "甲", 1)
	clan := f.found(t, leader, sl, "王國")
	f.s.JoinRequest(sa, a)
	f.s.JoinResponse(sl, leader, a.CharID, true)

	clan.HasHouse = 1
	f.s.Leave(sl, leader, "王國")
	clan.HasHouse, clan.HasCastle = 0, 1
	f.s.Leave(sl, leader, "王國")
	if len(f.saved(t)) != 1 {
		t.Fatal("擁有城堡或小屋不可解散")
	}
	clan.HasCastle = 0
	f.s.Leave(sl, leader, "王國")
	if len(f.saved(t)) != 0 || leader.ClanID != 0 || a.ClanID != 0 || f.deps.World.Clans.ClanCount() != 0 {
		t.Fatalf("解散後=%v", f.saved(t))
	}
}

// 回歸測試

func TestClanDissolveClearsWarehouse(t *testing.T) {
	f := newClanFlow(t)
	leader, sl := f.member(t, "王子", 0)
	f.found(t, leader, sl, "王國")
	w := NewWarehouseSystem(f.deps)
	potion := give(t, f.deps, leader, itemPotion, 5)
	w.HandleWarehouseOp(sl, dwords(potion.ObjectID, 5), opClanDeposit, 1, leader)
	f.s.Leave(sl, leader, "王國")

	other, so := f.member(t, "公主", 0)
	f.found(t, other, so, "王國")
	rows, err := f.deps.WarehouseRepo.Load(context.Background(), "王國", handler.WhTypeClan)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("新血盟接收了 %d 筆舊道具", len(rows))
	}
}

// 修正前解散的血盟可能留下倉庫資料；同名的新血盟不可接收。
func TestClanCreateClearsLeftoverWarehouse(t *testing.T) {
	f := newClanFlow(t)
	ctx := context.Background()
	if err := f.deps.WarehouseRepo.Present(ctx, []string{"王國"}, persist.WarehouseItem{
		CharName: "前盟主", WhType: handler.WhTypeClan, ItemID: itemPotion, Count: 5,
	}, true); err != nil {
		t.Fatal(err)
	}
	leader, sl := f.member(t, "王子", 0)
	f.found(t, leader, sl, "王國")
	rows, err := f.deps.WarehouseRepo.Load(ctx, "王國", handler.WhTypeClan)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("新血盟接收了 %d 筆舊道具", len(rows))
	}
}

// 聯合血盟：另一個血盟的君主申請，同意者的血盟吃下整個舊血盟（含離線成員）。
func TestClanMerge(t *testing.T) {
	f := newClanFlow(t)
	king, sk := f.member(t, "大王", 0)
	prince, sp := f.member(t, "小王", 0)
	a, sa := f.member(t, "甲", 1)
	f.found(t, king, sk, "大國")
	small := f.found(t, prince, sp, "小國")
	f.s.JoinRequest(sa, a)
	f.s.JoinResponse(sp, prince, a.CharID, true)
	off := offlineChar(t, f.deps, f.db, "離線丁")
	if err := f.deps.ClanRepo.AddMember(context.Background(), small.ClanID, small.ClanName, off.ID, off.Name, world.ClanRankPublic); err != nil {
		t.Fatal(err)
	}
	f.deps.World.Clans.AddMember(small.ClanID, &world.ClanMember{CharID: off.ID, CharName: off.Name, Rank: world.ClanRankPublic})

	// 一般成員、沒完成 45 級試煉的人都不能併盟；小王有城堡也不行
	f.s.JoinRequest(sa, a)
	if a.PendingYesNoType == 97 {
		t.Fatal("一般成員不能發起聯合血盟")
	}
	guest, sg := f.member(t, "寄居", 0)
	guest.ClanID = small.ClanID
	if f.s.canRequestMerge(sg, guest) {
		t.Fatal("在別人血盟裡的王族不能代替盟主發起聯合血盟")
	}
	guest.ClanID = 0
	f.s.JoinRequest(sp, prince)
	f.s.JoinResponse(sk, king, prince.CharID, true)
	if prince.ClanID == king.ClanID {
		t.Fatal("大王沒完成 45 級試煉不能收聯合血盟")
	}
	king.SetQuestStep(questLevel45, 255)
	f.deps.Config.Gameplay.ClanAlliance = false
	f.s.JoinResponse(sk, king, prince.CharID, true)
	if prince.ClanID == king.ClanID {
		t.Fatal("伺服器關閉聯合血盟時不能併盟")
	}
	f.deps.Config.Gameplay.ClanAlliance = true
	small.HasHouse = 1
	f.s.JoinResponse(sk, king, prince.CharID, true)
	if prince.ClanID == king.ClanID {
		t.Fatal("有血盟小屋的血盟不能被併")
	}
	small.HasHouse = 0

	f.s.JoinResponse(sk, king, prince.CharID, true)
	big := f.deps.World.Clans.GetClan(king.ClanID)
	if f.deps.World.Clans.GetClan(small.ClanID) != nil || len(big.Members) != 4 {
		t.Fatalf("舊血盟應消失、新血盟 4 人：%d", len(big.Members))
	}
	for _, p := range []*world.PlayerInfo{prince, a} {
		if p.ClanID != big.ClanID || p.ClanName != "大國" || p.ClanRank != world.ClanRankLeaguePublic {
			t.Fatalf("%s 血盟=%d/%s 階級=%d", p.Name, p.ClanID, p.ClanName, p.ClanRank)
		}
	}
	if king.ClanRank != world.ClanRankLeaguePrince {
		t.Fatalf("邀請者應升為聯盟君主：%d", king.ClanRank)
	}
	got := f.saved(t)
	if _, ok := got["小國"]; ok {
		t.Fatal("資料庫舊血盟沒刪")
	}
	if g := got["大國"]; len(g) != 4 || g[king.CharID] != world.ClanRankLeaguePrince || g[off.ID] != world.ClanRankLeaguePublic || g[a.CharID] != world.ClanRankLeaguePublic {
		t.Fatalf("資料庫=%v", got["大國"])
	}
	row, err := f.deps.CharRepo.LoadByName(context.Background(), "離線丁")
	if err != nil || row.ClanID != big.ClanID || row.ClanRank != world.ClanRankLeaguePublic {
		t.Fatalf("離線角色=%+v err=%v", row, err)
	}
}

// 聯合血盟後，聯盟君主仍能管理血盟：授予聯盟階級、換盟徽；誰都不能把盟主降級。
func TestClanLeaguePrinceKeepsAuthority(t *testing.T) {
	f := newClanFlow(t)
	f.deps.Config.Gameplay.ClanAlliance = true
	king, sk := f.member(t, "大王", 0)
	guard, sg := f.member(t, "守護", 1)
	prince, sp := f.member(t, "小王", 0)
	knight, sn := f.member(t, "騎士", 1)
	big := f.found(t, king, sk, "大國")
	f.s.JoinResponse(sk, king, guard.CharID, true)
	f.s.ChangeRank(sk, king, world.ClanRankGuardian, guard.Name)
	f.found(t, prince, sp, "小國")
	f.s.JoinResponse(sp, prince, knight.CharID, true)
	king.SetQuestStep(questLevel45, 255)
	f.s.JoinResponse(sk, king, prince.CharID, true)
	if king.ClanRank != world.ClanRankLeaguePrince || len(big.Members) != 4 {
		t.Fatalf("聯合血盟失敗：階級=%d 人數=%d", king.ClanRank, len(big.Members))
	}

	steps := []struct {
		name   string
		by     *world.PlayerInfo
		sess   *l1net.Session
		rank   int16
		target *world.PlayerInfo
		want   int16 // 對象之後的階級
	}{
		{"只有王族能當副君主", king, sk, world.ClanRankLeagueVicePrince, knight, world.ClanRankLeaguePublic},
		{"授予副君主", king, sk, world.ClanRankLeagueVicePrince, prince, world.ClanRankLeagueVicePrince},
		{"副君主授予聯盟守護騎士", prince, sp, world.ClanRankLeagueGuardian, knight, world.ClanRankLeagueGuardian},
		{"副君主不能降盟主", prince, sp, world.ClanRankLeaguePublic, king, world.ClanRankLeaguePrince},
		{"守護騎士不能降盟主", guard, sg, world.ClanRankPublic, king, world.ClanRankLeaguePrince},
		{"聯盟守護騎士不能動幹部", knight, sn, world.ClanRankLeaguePublic, prince, world.ClanRankLeagueVicePrince},
		{"聯盟君主調整原本的守護騎士", king, sk, world.ClanRankLeagueProbation, guard, world.ClanRankLeagueProbation},
		{"聯盟守護騎士調整見習", knight, sn, world.ClanRankLeaguePublic, guard, world.ClanRankLeaguePublic},
	}
	for _, step := range steps {
		f.s.ChangeRank(step.sess, step.by, step.rank, step.target.Name)
		saved := f.saved(t)["大國"][step.target.CharID]
		if step.target.ClanRank != step.want || saved != step.want || big.Members[step.target.CharID].Rank != step.want {
			t.Fatalf("%s：線上=%d 資料庫=%d 應為 %d", step.name, step.target.ClanRank, saved, step.want)
		}
	}

	t.Chdir(t.TempDir())
	if err := os.Mkdir("emblem", 0o700); err != nil {
		t.Fatal(err)
	}
	f.s.UploadEmblem(sp, prince, make([]byte, 384))
	if big.EmblemID != 0 {
		t.Fatal("副君主不能換盟徽")
	}
	f.s.UploadEmblem(sk, king, make([]byte, 384))
	if big.EmblemID == 0 {
		t.Fatal("聯盟君主應能換盟徽")
	}
}
