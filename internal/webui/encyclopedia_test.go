package webui

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/data"
)

func TestParseItemDescAndFormatting(t *testing.T) {
	got := parseItemDesc([]byte("\xef\xbb\xbf11686\r\n9 是漂浮之眼的嫩肉。\r\n10 吃了能夠增加飽度。\r\n壞掉的一行\r\n"))
	if len(got) != 2 || got[9] != "是漂浮之眼的嫩肉。" || got[10] != "吃了能夠增加飽度。" {
		t.Fatalf("got=%v", got)
	}
	for in, want := range map[int]string{1_000_000: "100%", 300_000: "30%", 5_000: "0.5%", 123: "0.0123%", 0: "0%"} {
		if got := percent(in); got != want {
			t.Errorf("percent(%d)=%s want %s", in, got, want)
		}
	}
	if quantity(1, 1) != "1" || quantity(10, 30) != "10 ～ 30" || quantity(0, 0) != "1" {
		t.Fatal("數量文字不對")
	}
}

func TestPagerKeepsFilters(t *testing.T) {
	q := map[string][]string{"q": {"哥布林"}, "min": {""}, "page": {"2"}}
	p := newPager("/monsters", q, 2, 120)
	if p.Pages != 3 || p.Prev != "/monsters?q=%E5%93%A5%E5%B8%83%E6%9E%97" || !strings.Contains(p.Next, "page=3") || !strings.Contains(p.Next, "q=") {
		t.Fatalf("%+v", p)
	}
	if p := newPager("/items", nil, 99, 10); p.Page != 1 || p.Prev != "" || p.Next != "" {
		t.Fatalf("超出範圍要夾回 %+v", p)
	}
	if rows := pageSlice(make([]int, 120), 3); len(rows) != 20 {
		t.Fatalf("最後一頁 %d 筆", len(rows))
	}
}

// 用真的資料檔把圖鑑頁面跑一遍：樣板欄位打錯、資料關聯錯誤都會在這裡現形。
func TestEncyclopediaPagesWithRealData(t *testing.T) {
	gd, err := loadGameData("../..")
	if err != nil {
		t.Fatal(err)
	}
	if gd.cat == nil || len(gd.cat.monsters) < 1000 || len(gd.cat.droppedBy) < 100 {
		t.Fatalf("圖鑑資料不完整 cat=%+v", gd.cat)
	}
	a, err := newApp(slog.New(slog.DiscardHandler), config{}, "test", nil, gd)
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) (int, string) {
		r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+path, nil)
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}

	// 哥布林（45008）：有掉落、有出沒點，掉落的金幣要連到道具頁
	if code, body := get("/monsters/45008"); code != 200 || !strings.Contains(body, "哥布林") || !strings.Contains(body, `href="/items/40308"`) || !strings.Contains(body, "出沒地點") {
		t.Fatalf("怪物頁 code=%d", code)
	}
	// 閃電球（45549）等級有範圍，有回復與減免的怪物也要列出來
	if _, body := get("/monsters/45549"); !strings.Contains(body, "7～50") || !strings.Contains(body, "等級 × 等級") || !strings.Contains(body, "緩速與吸魔無效") {
		t.Error("怪物頁沒有顯示等級範圍")
	}
	// 炎魔（45752）被打倒後變成 45753，兩邊的頁面都要看得出來
	for id, want := range map[int][]string{
		45752: {"被打倒後變成 炎魔", "看得到隱身"}, 45753: {"由 炎魔（45752）變身而來"}, 45600: {"主動攻擊王族", "主動攻擊黑暗精靈"},
		45189: {"會變成目標的樣子"}, 45393: {"會瞬移"}, 45060: {"會撿走地上道具"}, 45672: {"二段加速"},
	} {
		_, body := get("/monsters/" + strconv.Itoa(id))
		for _, text := range want {
			if !strings.Contains(body, text) {
				t.Errorf("怪物 %d 的頁面沒有「%s」", id, text)
			}
		}
	}
	for _, m := range gd.cat.monsters {
		if m.HPR > 0 && m.MPR > 0 && m.DamageReduction > 0 {
			_, body := get("/monsters/" + strconv.Itoa(int(m.NpcID)))
			if !strings.Contains(body, "自動回血") || !strings.Contains(body, "自動回魔") || !strings.Contains(body, "物理傷害減免") {
				t.Errorf("%s 的頁面沒有顯示回復或減免", m.Name)
			}
			break
		}
	}
	// 金幣頁要列出掉落的怪物並連回怪物頁
	if code, body := get("/items/40308"); code != 200 || !strings.Contains(body, `href="/monsters/45008"`) {
		t.Fatalf("道具頁 code=%d", code)
	}
	// 說明文字：有檔案時顯示、沒有檔案時提示
	desc := a.data.cat.description(a.data.items[40100].ItemDescID)
	if _, body := get("/items/40100"); desc != "" && !strings.Contains(body, desc) {
		t.Fatal("瞬間移動卷軸的說明沒有顯示")
	}
	for _, path := range []string{"/items", "/items?q=瞬間&group=scroll", "/items?group=potion&page=2", "/monsters", "/monsters?q=哥布林", "/monsters?min=40&max=50&boss=1"} {
		if code, _ := get(path); code != 200 {
			t.Errorf("%s code=%d", path, code)
		}
	}
	if code, body := get("/monsters?q=哥布林"); code != 200 || !strings.Contains(body, `href="/monsters/45008"`) {
		t.Fatal("搜尋哥布林要找到 45008")
	}
	for _, path := range []string{"/items/abc", "/items/99999999", "/monsters/1", "/monsters/x"} {
		if code, _ := get(path); code != http.StatusNotFound {
			t.Errorf("%s 應為 404，code=%d", path, code)
		}
	}
}

func TestEncyclopediaWithoutCatalog(t *testing.T) {
	a := newAddApp(t, nil) // gameData 只有道具、沒有圖鑑資料
	r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/monsters", nil)
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "找不到符合的怪物") {
		t.Fatalf("code=%d", w.Code)
	}
	r = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/items/1", nil)
	w = httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "長劍") {
		t.Fatalf("code=%d", w.Code)
	}
}

// 分類頁籤：數量依目前關鍵字統計，連結保留關鍵字，目前分頁標示為 on。
func TestItemTabs(t *testing.T) {
	a := newAddApp(t, nil)
	get := func(path string) string {
		r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+path, nil)
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s code=%d", path, w.Code)
		}
		return w.Body.String()
	}
	body := get("/items?q=" + "長")
	if !strings.Contains(body, `class="tab on" href="/items?q=%E9%95%B7"`) || !strings.Contains(body, `href="/items?group=weapon&amp;q=%E9%95%B7"`) {
		t.Fatalf("頁籤連結要保留關鍵字並標出目前頁籤")
	}
	body = get("/items?group=weapon")
	if !strings.Contains(body, `class="tab on" href="/items?group=weapon"`) || strings.Contains(body, "皮盔甲") {
		t.Fatal("選了武器頁籤只該列武器")
	}
	tabs := itemTabs("", "armor", map[string]int{"weapon": 3, "armor": 2, "potion": 0}, 5)
	if len(tabs) != 3 || tabs[0].Label != "全部" || tabs[0].On || !tabs[2].On || tabs[2].Count != 2 {
		t.Fatalf("%+v", tabs)
	}
}

func TestSkillCatalogAndPage(t *testing.T) {
	gd, err := loadGameData("../..")
	if err != nil {
		t.Fatal(err)
	}
	sc := gd.skillCat
	if sc == nil || len(sc.skills) < 150 {
		t.Fatalf("技能資料不完整 %v", sc)
	}
	for _, s := range sc.skills {
		if s.Name == "none" || s.SkillLevel == 0 {
			t.Fatalf("不該列入圖鑑 %+v", s)
		}
	}
	// 每個職業頁籤都要有技能，而且每個圖鑑技能至少屬於一個職業
	inClass := map[int32]bool{}
	for _, c := range skillClasses {
		n := 0
		for _, s := range sc.skills {
			if slices.Contains(c.Levels, s.SkillLevel) {
				n++
				inClass[s.SkillID] = true
			}
		}
		if n == 0 {
			t.Errorf("%s 沒有任何技能", c.Label)
		}
	}
	for _, s := range sc.skills {
		if !inClass[s.SkillID] {
			t.Errorf("%s（%d 級）不屬於任何職業", s.Name, s.SkillLevel)
		}
	}
	// 法師 1 級魔法書與學習等級（法師 4 級、王族 10 級、騎士 50 級）
	book := sc.books["初級治癒術"]
	if book != 45000 || sc.learnLevel(book, 3) != 4 || sc.learnLevel(book, 0) != 10 || sc.learnLevel(book, 1) != 50 || sc.learnLevel(book, 5) != 0 {
		t.Fatalf("魔法書對照不對 book=%d", book)
	}

	a, err := newApp(slog.New(slog.DiscardHandler), config{}, "test", nil, gd)
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) (int, string) {
		r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+path, nil)
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	code, body := get("/skills?class=wizard")
	if code != 200 || !strings.Contains(body, "初級治癒術") || !strings.Contains(body, "10 級魔法") || !strings.Contains(body, `href="/items/45000"`) {
		t.Fatalf("法師頁 code=%d", code)
	}
	if strings.Contains(body, "衝擊之暈") {
		t.Fatal("法師頁不該有騎士技能")
	}
	if _, body := get("/skills?class=knight"); !strings.Contains(body, "衝擊之暈") {
		t.Fatal("騎士頁要有衝擊之暈")
	}
	// 客戶端法術圖示表沒有的技能不能拿技能書的通用圖示頂替：騎士頁的衝擊之暈要是空白框，法師頁的初級治癒術要有圖
	// 圖示：法術圖示表有的技能顯示圖，表上沒有的（87 號以後的騎士技能）顯示空白框，不能拿技能書圖示頂替
	a.icons = &dirIcons{ids: map[int32]bool{100: true, 252: true, 1624: true}, spellIDs: []int32{100}}
	if _, body := get("/skills?class=wizard&q=初級治癒術"); !strings.Contains(body, `/icons/100.png`) {
		t.Fatal("初級治癒術要有圖示")
	}
	if _, body := get("/skills?class=knight&q=衝擊之暈"); !strings.Contains(body, `/icons/1624.png`) || strings.Contains(body, `/icons/252.png`) {
		t.Fatal("衝擊之暈要用補充表的圖示 1624，不能用技能書圖示")
	}
	if _, body := get("/skills?class=knight&q=增幅防禦"); !strings.Contains(body, `icon no-img`) {
		t.Fatal("圖示檔不存在的技能要顯示空白框")
	}
	if _, body := get("/skills?class=nope&q=冰箭"); !strings.Contains(body, "冰箭") {
		t.Fatal("未知職業退回第一個頁籤，搜尋仍要有效")
	}
	if code, body := get("/skills?class=wizard&q=找不到的名字"); code != 200 || !strings.Contains(body, "找不到符合的魔法或技能") {
		t.Fatalf("空結果 code=%d", code)
	}
}

func TestSkillFormatting(t *testing.T) {
	for in, want := range map[int]string{0: "", 45: "45 秒", 3600: "1 小時", 5400: "1 小時 30 分", 1805: "30 分 5 秒"} {
		if got := skillDuration(in); got != want {
			t.Errorf("skillDuration(%d)=%q，應為 %q", in, got, want)
		}
	}
	for in, want := range map[int]string{0: "", 99: "", 100: "0.1 秒", 1000: "1 秒", 1500: "1.5 秒"} {
		if got := skillReuse(in); got != want {
			t.Errorf("skillReuse(%d)=%q，應為 %q", in, got, want)
		}
	}
	for _, tc := range []struct {
		s    data.SkillInfo
		want string
	}{
		{data.SkillInfo{Target: "attack"}, "攻擊"},
		{data.SkillInfo{Target: "buff", Type: 16}, "治癒"},
		{data.SkillInfo{Target: "none", BuffDuration: 60}, "輔助"},
		{data.SkillInfo{Target: "none"}, "其他"},
	} {
		if got := skillKind(&tc.s); got != tc.want {
			t.Errorf("skillKind(%+v)=%q，應為 %q", tc.s, got, tc.want)
		}
	}
	for _, tc := range []struct {
		s    data.SkillInfo
		want string
	}{
		{data.SkillInfo{Ranged: -1}, "接觸"}, {data.SkillInfo{}, "自身"},
		{data.SkillInfo{Ranged: 10, Area: 3}, "10 格・範圍 3 格"}, {data.SkillInfo{Ranged: 0, Area: -1}, "自身・全畫面"},
	} {
		if got := skillReach(&tc.s); got != tc.want {
			t.Errorf("skillReach(%+v)=%q，應為 %q", tc.s, got, tc.want)
		}
	}
	if got := skillGroupTitle(skillClasses[2], 17); got != "妖精專屬技能 1" {
		t.Errorf("標題 %q", got)
	}
	if got := skillGroupTitle(skillClasses[3], 3); got != "3 級魔法" {
		t.Errorf("標題 %q", got)
	}
}

func TestSkillTexts(t *testing.T) {
	missing, err := loadSkillTexts(filepath.Join(t.TempDir(), "none.yaml"))
	if err != nil || len(missing) != 0 {
		t.Fatalf("沒有說明檔應回傳空表 got=%v err=%v", missing, err)
	}
	path := filepath.Join(t.TempDir(), "skilldesc.yaml")
	if err := os.WriteFile(path, []byte("skills:\n  - name: 日光術\n    target: 施法者\n    desc: 照亮周圍。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := loadSkillTexts(path)
	if err != nil || got["日光術"].Desc != "照亮周圍。" || got["日光術"].Target != "施法者" {
		t.Fatalf("got=%v err=%v", got, err)
	}
	if err := os.WriteFile(path, []byte("skills: [oops"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSkillTexts(path); err == nil {
		t.Fatal("壞掉的說明檔要回報錯誤")
	}

	gd, err := loadGameData("../..")
	if err != nil {
		t.Fatal(err)
	}
	gd.skillCat.texts = map[string]skillText{"日光術": {Target: "施法者", Desc: "照亮周圍。"}}
	a, err := newApp(slog.New(slog.DiscardHandler), config{}, "test", nil, gd)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/skills?class=wizard&q=日光術", nil)
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if body := w.Body.String(); !strings.Contains(body, "照亮周圍。") || !strings.Contains(body, "對象：施法者") {
		t.Fatal("說明文字沒有顯示")
	}
}

// 補充表裡的每個 skill_id 都要是圖鑑會列出的技能，圖示編號不重複（重複代表比對時貼錯）。
func TestSkillIconOverrides(t *testing.T) {
	gd, err := loadGameData("../..")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int32]int32{}
	for id, icon := range gd.skillCat.icons {
		if gd.skillCat.byID[id] == nil {
			t.Errorf("補充表的 %d 不是圖鑑技能", id)
		}
		if other, dup := seen[icon]; dup {
			t.Errorf("圖示 %d 同時給了 %d 與 %d", icon, other, id)
		}
		seen[icon] = id
	}
	if len(gd.skillCat.icons) < 40 {
		t.Fatalf("補充表只有 %d 筆", len(gd.skillCat.icons))
	}
}
