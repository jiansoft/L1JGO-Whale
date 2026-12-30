package webui

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestCharSortNormalizationAndHeaders(t *testing.T) {
	if k, d, order := normalizeCharSort("", ""); k != "" || d != "" || order != defaultCharOrder {
		t.Fatalf("empty sort = (%q, %q, %q)", k, d, order)
	}
	if k, d, order := normalizeCharSort("level; DROP TABLE characters", "asc"); k != "" || d != "" || order != defaultCharOrder {
		t.Fatalf("invalid sort = (%q, %q, %q)", k, d, order)
	}
	if k, d, order := normalizeCharSort("level", "bad"); k != "level" || d != "desc" || !strings.Contains(order, "c.level DESC") {
		t.Fatalf("level default dir = (%q, %q, %q)", k, d, order)
	}
	if k, d, order := normalizeCharSort("name", ""); k != "name" || d != "asc" || !strings.Contains(order, "c.name ASC") {
		t.Fatalf("name default dir = (%q, %q, %q)", k, d, order)
	}
	if k, d, order := normalizeCharSort("exp", "asc"); k != "exp" || d != "asc" || !strings.Contains(order, "c.exp ASC") {
		t.Fatalf("exp asc = (%q, %q, %q)", k, d, order)
	}
	for _, col := range charSortCols {
		k, d, order := normalizeCharSort(col.Key, "asc")
		if k != col.Key || d != "asc" || !strings.Contains(order, "ASC") {
			t.Fatalf("charSort %s asc = (%q, %q, %q)", col.Key, k, d, order)
		}
		k, d, order = normalizeCharSort(col.Key, "desc")
		if k != col.Key || d != "desc" || !strings.Contains(order, "DESC") {
			t.Fatalf("charSort %s desc = (%q, %q, %q)", col.Key, k, d, order)
		}
	}
	headers := buildCharSortHeaders("勇者", "level", "desc")
	if len(headers) != 14 {
		t.Fatalf("got %d headers, want 14", len(headers))
	}
	var foundLevel, foundName bool
	foundStats := map[string]bool{}
	for _, h := range headers {
		if !strings.Contains(h.Href, "q=%E5%8B%87%E8%80%85") {
			t.Fatalf("header %q dropped q param: %s", h.Label, h.Href)
		}
		if h.Label == "等級" {
			foundLevel = true
			if !h.Active || h.Dir != "desc" || !strings.Contains(h.Href, "dir=asc") {
				t.Fatalf("level header=%+v", h)
			}
		}
		if h.Label == "角色" {
			foundName = true
			if h.Active || h.Dir != "" || !strings.Contains(h.Href, "dir=asc") {
				t.Fatalf("name header=%+v", h)
			}
		}
		switch h.Label {
		case "力量", "敏捷", "體質", "精神", "智力", "魅力":
			foundStats[h.Label] = true
			if !h.Right || h.Active || h.Dir != "" || !strings.Contains(h.Href, "dir=desc") {
				t.Fatalf("stat header=%+v", h)
			}
		}
	}
	if !foundLevel || !foundName || len(foundStats) != 6 {
		t.Fatalf("missing expected headers: level=%v name=%v stats=%v", foundLevel, foundName, foundStats)
	}
}

func TestCharListBackURLHelpers(t *testing.T) {
	if got := buildListURL("/characters", nil, 1); got != "/characters" {
		t.Fatalf("buildListURL empty = %q", got)
	}
	q := url.Values{"q": {"勇者"}, "sort": {"str"}, "dir": {"desc"}}
	listURL := buildListURL("/characters", q, 2)
	if !strings.Contains(listURL, "/characters?") || !strings.Contains(listURL, "page=2") || !strings.Contains(listURL, "sort=str") || !strings.Contains(listURL, "dir=desc") || !strings.Contains(listURL, "q=%E5%8B%87%E8%80%85") {
		t.Fatalf("buildListURL = %q", listURL)
	}
	if got := backTarget(""); got != "" {
		t.Fatalf("backTarget empty = %q", got)
	}
	if got := backTarget("/characters"); got != "" {
		t.Fatalf("backTarget default = %q", got)
	}
	if got := backTarget(listURL); got != listURL {
		t.Fatalf("backTarget listURL = %q, want %q", got, listURL)
	}
	for _, bad := range []string{"", "://bad", "https://evil.example/characters", "//evil.example/characters", "/items", "/clans"} {
		if got := safeBackURL(bad); got != "/characters" {
			t.Errorf("safeBackURL(%q) = %q, want /characters", bad, got)
		}
	}
	for _, ok := range []string{"/characters", listURL, "/clans/3?dir=desc&page=2&sort=level"} {
		if got := safeBackURL(ok); got != ok {
			t.Errorf("safeBackURL(%q) = %q, want %q", ok, got, ok)
		}
	}
}

func TestCharPagerSized(t *testing.T) {
	q := url.Values{"q": {"勇者"}, "sort": {"exp"}, "dir": {"asc"}}
	pg := newPagerSized("/characters", q, 2, 65, charPageSize)
	if pg.Page != 2 || pg.Pages != 3 {
		t.Fatalf("pager = %+v, want page=2 pages=3", pg)
	}
	if !strings.Contains(pg.Prev, "dir=asc") || !strings.Contains(pg.Prev, "sort=exp") || strings.Contains(pg.Prev, "page=") {
		t.Fatalf("unexpected Prev: %s", pg.Prev)
	}
	if !strings.Contains(pg.Next, "page=3") || !strings.Contains(pg.Next, "q=%E5%8B%87%E8%80%85") {
		t.Fatalf("unexpected Next: %s", pg.Next)
	}
	clamped := newPagerSized("/characters", nil, 99, 26, charPageSize)
	if clamped.Page != 2 || clamped.Pages != 2 || clamped.Next != "" || clamped.Last != "" || clamped.First != "/characters" || clamped.Prev != "/characters" {
		t.Fatalf("clamped pager = %+v", clamped)
	}
	win := newPagerSized("/characters", nil, 1, 375, charPageSize)
	if win.Pages != 15 || len(win.Items) != 10 || win.Items[0].Num != 1 || !win.Items[0].Active || win.Items[9].Num != 10 || win.Last != "/characters?page=15" {
		t.Fatalf("window pager (page 1) = %+v", win)
	}
	endWin := newPagerSized("/characters", nil, 15, 375, charPageSize)
	if len(endWin.Items) != 10 || endWin.Items[0].Num != 6 || endWin.Items[9].Num != 15 || !endWin.Items[9].Active {
		t.Fatalf("window pager (page 15) = %+v", endWin)
	}
}

func TestRedesignHelpersAndAssets(t *testing.T) {
	if got := firstRune("諸神殿堂"); got != "諸" {
		t.Fatalf("firstRune = %q, want 諸", got)
	}
	if got := firstRune(""); got != "?" {
		t.Fatalf("firstRune empty = %q, want ?", got)
	}
	if slices, total := buildClassDonut(nil); slices != nil || total != 0 {
		t.Fatalf("empty donut = %v, %d", slices, total)
	}
	slices, total := buildClassDonut([]countRow{{Key: 0, Count: 3}, {Key: 99, Count: 1}})
	if total != 4 || len(slices) != 2 || slices[0].Color != classColors[0] || slices[1].Color != "#a1a1aa" {
		t.Fatalf("donut = %+v, total = %d", slices, total)
	}
	rec := httptest.NewRecorder()
	serveAsset("text/css; charset=utf-8", []byte("body{}")).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app.css", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/css; charset=utf-8" || rec.Body.String() != "body{}" {
		t.Fatalf("serveAsset = %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
}

func TestLoopbackDetection(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:8080": true, "localhost:8080": true, "[::1]:8080": true,
		"0.0.0.0:8080": false, ":8080": false, "192.168.1.2:8080": false, "evil.example:80": false,
	} {
		if got := isLoopback(addr); got != want {
			t.Errorf("isLoopback(%q)=%v want=%v", addr, got, want)
		}
	}
}

// 樣板欄位打錯只會在執行期才爆，這裡用假資料把角色頁跑一遍。
func TestCharacterTemplateRendersAndSumsStats(t *testing.T) {
	gd := &gameData{items: map[int32]itemTemplate{
		1: {Name: "長劍", Category: "weapon", AddStr: 2, Weight: 30000, HitModifier: 2, DmgModifier: 1},
		2: {Name: "皮盔甲", Category: "armor", Type: "armor", AC: -2, Weight: 120000, WeightReduction: 10, AddHPR: 1, DefFire: 5, RegistStun: 3},
		3: {Name: "輕物", Category: "etc", Weight: 100},
	}}
	page := buildCharacterPage(gd, character{Name: "<b>x</b>", Str: 16, Con: 16, ClassType: 1, KnownSpells: []byte("[1]")},
		[]itemRow{
			{ItemID: 1, Count: 1, Enchant: 7, Bless: 1, Equipped: true, Identified: true, Slot: 11},
			{ItemID: 2, Count: 1, Enchant: 3, Bless: 0, Equipped: true, Identified: true, Slot: 2},
			{ItemID: 3, Count: 1, Identified: true},
		}, nil, []buffRow{{SkillID: 1, Str: 5, Remaining: 3661}, {SkillID: 14, Remaining: 600}}, []questRow{{QuestID: 1}}, []petRow{{}})

	if total := page.Stats[0].Total(); total != 23 {
		t.Fatalf("力量合計=%d want=23", total)
	}
	if ac := page.Extra[0].Equip; ac != -5 {
		t.Fatalf("裝備 AC=%d want=-5", ac)
	}
	if page.Weight != 151 || page.MaxWeight <= 0 || page.WeightPercent < 0 {
		t.Fatalf("weight=%d/%d (%d%%)", page.Weight, page.MaxWeight, page.WeightPercent)
	}
	if page.Extra[3].Equip != 2 || page.Extra[4].Equip != 1 || page.Extra[5].Equip != 1 || page.ElemResists[0].Equip != 5 || page.StatusResists[0].Equip != 3 {
		t.Fatalf("extra=%v elem=%v status=%v", page.Extra, page.ElemResists, page.StatusResists)
	}
	warnPage := buildCharacterPage(gd, character{Str: 10, Con: 10}, []itemRow{{ItemID: 1, Count: 30, Identified: true}}, nil, nil, nil, nil)
	if warnPage.WeightState != "warn" {
		t.Fatalf("warn weight state=%q (%d/%d %d%%)", warnPage.WeightState, warnPage.Weight, warnPage.MaxWeight, warnPage.WeightPercent)
	}
	overPage := buildCharacterPage(gd, character{Str: 10, Con: 10}, []itemRow{{ItemID: 1, Count: 60, Identified: true}}, nil, nil, nil, nil)
	if overPage.WeightState != "over" {
		t.Fatalf("over weight state=%q (%d/%d %d%%)", overPage.WeightState, overPage.Weight, overPage.MaxWeight, overPage.WeightPercent)
	}
	if page.Equipped[1].Name != "+3 皮盔甲" || page.Equipped[0].Name != "" || len(page.Equipped) != 14 || page.EquippedCount != 2 || page.Buffs[0].Remaining != "1:01:01" {
		t.Fatalf("equipped=%v buffs=%v", page.Equipped, page.Buffs)
	}
	a, err := newApp(slog.New(slog.DiscardHandler), config{}, "test", nil, gd)
	if err != nil {
		t.Fatal(err)
	}
	var charBuf bytes.Buffer
	page.BackURL = "/characters?dir=desc&page=2&q=%E4%BA%9E%E4%B8%81&sort=str"
	page.BackTarget = backTarget(page.BackURL)
	if err := a.pages["character"].Execute(&charBuf, view{Data: page}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`← 返回清單`, `href="/characters?dir=desc&amp;page=2&amp;q=%E4%BA%9E%E4%B8%81&amp;sort=str"`, `/itemflow?back=%2fcharacters`} {
		if !strings.Contains(strings.ToLower(charBuf.String()), strings.ToLower(want)) {
			t.Fatalf("character page missing %q", want)
		}
	}
	sampleChars := []charView{{charSummary: charSummary{
		ID: 1, Name: "亞丁騎士", Account: "acc", ClassType: 1, Level: 52, Exp: 12345,
		Str: 21, Dex: 14, Con: 18, Wis: 11, Intel: 9, Cha: 12,
		ClanName: "王族血盟", Online: true,
	}, MapName: "說話之島"}}
	donut, total := buildClassDonut([]countRow{{Key: 1, Count: 5}})
	if err := a.pages["overview"].Execute(io.Discard, view{Nav: "overview", Data: overviewPage{
		GameUp: true, GameAddr: "127.0.0.1:2000",
		OnlineRate: "20.0%", GoldBodyPct: 62, GoldWhPct: 38,
		Stats:      serverStats{Accounts: 10, OnlineAccounts: 2, Characters: 15, Adena: 50000, WarehouseAdena: 30000, DBSize: "12 MB"},
		Classes:    []bar{{Label: "騎士", Count: 5, Percent: 100}},
		Levels:     []bar{{Label: "Lv 50–59", Count: 5, Percent: 100}},
		ClassDonut: donut,
		ClassTotal: total,
		Top:        sampleChars,
	}}); err != nil {
		t.Fatal(err)
	}
	var charsBuf bytes.Buffer
	backT := backTarget(buildListURL("/characters", url.Values{"q": {"亞丁"}, "sort": {"str"}, "dir": {"desc"}}, 2))
	if err := a.pages["characters"].Execute(&charsBuf, view{Nav: "characters", Data: charactersPage{
		Q: "亞丁", Sort: "str", Dir: "desc",
		SortHeaders: buildCharSortHeaders("亞丁", "str", "desc"),
		BackTarget:  backT,
		Rows:        sampleChars, Total: 65,
		Pager: newPagerSized("/characters", url.Values{"q": {"亞丁"}, "sort": {"str"}, "dir": {"desc"}}, 2, 65, charPageSize),
	}}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"力量", "敏捷", "體質", "精神", "智力", "魅力", "sort=str", "sort=con", `>21<`, `>18<`, `/characters/1?back=%2fcharacters`} {
		if !strings.Contains(strings.ToLower(charsBuf.String()), strings.ToLower(want)) {
			t.Fatalf("characters page missing %q", want)
		}
	}
	if err := a.pages["clans"].Execute(io.Discard, view{Nav: "clans", Data: []clanRow{
		{ID: 1, Name: "王族血盟", Leader: "君主", Castle: 4, House: 262145, Members: 28},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := a.pages["clan"].Execute(io.Discard, view{Nav: "clans", Data: clanDetailPage{
		Clan:        clanRow{ID: 1, Name: "王族血盟", Leader: "君主", Castle: 4, House: 262145, Members: 65},
		Sort:        "rank",
		Dir:         "asc",
		SortHeaders: buildSortHeaders("/clans/1", clanMemberSortCols, "", "rank", "asc"),
		Members: []clanMemberView{
			{clanMemberRow: clanMemberRow{ID: 1, Name: "君主", Account: "acc1", ClassType: 0, Level: 60, Exp: 99999, Rank: 10, Online: true}, MapName: "亞丁大陸"},
			{clanMemberRow: clanMemberRow{ID: 2, Name: "騎士團員", Account: "acc2", ClassType: 1, Level: 55, Exp: 55555, Rank: 7, Online: false}, MapName: "說話之島"},
		},
		Total:       65,
		OnlineCount: 1,
		Pager:       newPagerSized("/clans/1", url.Values{"sort": {"rank"}, "dir": {"asc"}}, 2, 65, charPageSize),
	}}); err != nil {
		t.Fatal(err)
	}
	if clanRankName(10) != "君主" || clanRankName(99) != "階級 99" || clanRankClass(10) != "gold" || clanRankClass(9) != "sky" || clanRankClass(7) != "" {
		t.Fatalf("unexpected clanRank helpers")
	}
	for _, col := range clanMemberSortCols {
		k, d, order := normalizeClanMemberSort(col.Key, "asc")
		if k != col.Key || d != "asc" || !strings.Contains(order, "ASC") {
			t.Fatalf("clanMemberSort %s asc = (%q, %q, %q)", col.Key, k, d, order)
		}
		k, d, order = normalizeClanMemberSort(col.Key, "desc")
		if k != col.Key || d != "desc" || !strings.Contains(order, "DESC") {
			t.Fatalf("clanMemberSort %s desc = (%q, %q, %q)", col.Key, k, d, order)
		}
	}
	if k, d, order := normalizeClanMemberSort("rank", "desc"); k != "rank" || d != "desc" || !strings.Contains(order, "DESC") {
		t.Fatalf("clan member rank desc = (%q, %q, %q)", k, d, order)
	}
	if k, d, order := normalizeClanMemberSort("bad", "asc"); k != "" || d != "" || order != defaultClanMemberOrder {
		t.Fatalf("clan member invalid sort = (%q, %q, %q)", k, d, order)
	}
}

// 武器顯示傷害、防具 AC 要計入衝裝、飾品不計。
func TestBuildTooltip(t *testing.T) {
	armor := buildTooltip(itemTemplate{Name: "皮盔甲", Category: "armor", Type: "armor", AC: -2, AddStr: 1}, 3, 0, "祝福")
	if armor.Base[0].Value != "-5" || armor.Quality != "blessed" || armor.Bonus[0] != "力量 +1" || armor.Classes != "全職業" {
		t.Fatalf("armor=%+v", armor)
	}
	ring := buildTooltip(itemTemplate{Category: "armor", Type: "ring", AC: -1, Weight: 2500}, 3, 1, "")
	if ring.Base[0].Value != "-1" || ring.Base[2].Value != "2.5" {
		t.Fatalf("ring=%+v", ring)
	}
}

func TestSlotOpen(t *testing.T) {
	done := map[int32]bool{79: true}
	for slot, want := range map[int16]bool{1: true, 14: true, 15: true, 16: false, 17: false, 20: false} {
		if got := slotOpen(slot, done); got != want {
			t.Errorf("slotOpen(%d)=%v want=%v", slot, got, want)
		}
	}
}

// 裝備視窗要照遊戲排成 3×5 格：頭盔在第一列中間、武器在最後一列中間，
// 戒指 3/4 任務沒做完是鎖定格，盾牌與褲子放在底下那一排。
func TestBuildDoll(t *testing.T) {
	worn := []itemView{
		{Slot: "頭盔", Name: "H", slotID: 1},
		{Slot: "武器", Name: "W", slotID: 11},
		{Slot: "耳環 2", Name: "E2", slotID: 19},
	}
	grid, strip := buildDoll(worn, map[int32]bool{79: true})
	if grid[1].Item == nil || grid[1].Item.Name != "H" || grid[13].Item == nil || grid[13].Item.Name != "W" {
		t.Fatalf("頭盔／武器位置不對 %+v", grid)
	}
	if grid[12].Locked || !grid[14].Locked {
		t.Fatalf("戒指 3 已完成任務不該鎖，戒指 4 該鎖：%v %v", grid[12].Locked, grid[14].Locked)
	}
	if grid[0].Slot != "耳環" || grid[0].Item != nil {
		t.Fatalf("第一格要是沒裝備的耳環：%+v", grid[0])
	}
	names := make([]string, 0, len(strip))
	for _, c := range strip {
		names = append(names, c.Slot)
	}
	if want := "符石,符石 2,盾牌,褲子,耳環 2"; strings.Join(names, ",") != want {
		t.Fatalf("底部一排=%v want=%s", names, want)
	}
	for _, c := range strip[:4] {
		if c.Locked {
			t.Fatalf("底部固定格不該鎖定：%+v", c)
		}
	}
}
