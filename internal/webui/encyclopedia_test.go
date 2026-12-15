package webui

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
