package webui

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

var testItems = map[int32]itemTemplate{
	1:     {ItemID: 1, Name: "長劍", Category: "weapon", InvGfx: 10, Bless: 1},
	2:     {ItemID: 2, Name: "銀長劍", Category: "weapon", Bless: 1},
	3:     {ItemID: 3, Name: "長劍製作書", Category: "etc", InvGfx: 11, Bless: 1},
	40308: {ItemID: 40308, Name: "金幣", Category: "etc", InvGfx: 12, Bless: 1},
	40006: {ItemID: 40006, Name: "松木魔杖", Category: "weapon", MaxChargeCount: 15, Bless: 0},
}

func TestSearchItems(t *testing.T) {
	hasIcon := func(gfx int32) bool { return gfx != 0 }
	names := func(q string) string {
		var out []string
		for _, h := range searchItems(testItems, q, hasIcon) {
			out = append(out, h.Name)
		}
		return strings.Join(out, ",")
	}
	// 完全相符 → 開頭相符 → 包含
	if got, want := names("長劍"), "長劍,長劍製作書,銀長劍"; got != want {
		t.Fatalf("長劍 → %s want %s", got, want)
	}
	if got := names("40308"); got != "金幣" {
		t.Fatalf("編號查詢 → %s", got)
	}
	if names("") != "" || names("  ") != "" || names("不存在") != "" {
		t.Fatal("空字串與查無資料應回傳空清單")
	}
	many := map[int32]itemTemplate{}
	for i := range int32(50) {
		many[i] = itemTemplate{ItemID: i, Name: "藥水", Category: "etc"}
	}
	if got := searchItems(many, "藥", hasIcon); len(got) != searchLimit || got[0].ID != 0 {
		t.Fatalf("應截斷為 %d 筆且依編號排序，len=%d", searchLimit, len(got))
	}
}

func TestParseAdd(t *testing.T) {
	base := func(kv ...string) url.Values {
		v := url.Values{"item_id": {"1"}, "count": {"1"}, "enchant": {"0"}, "bless": {""}, "wh": {"3"}}
		for i := 0; i < len(kv); i += 2 {
			v.Set(kv[i], kv[i+1])
		}
		return v
	}
	tests := []struct {
		name string
		form url.Values
		msg  string
	}{
		{name: "武器 +10", form: base("enchant", "10")},
		{name: "金幣大量", form: base("item_id", "40308", "count", "2000000000")},
		{name: "沒選道具", form: base("item_id", ""), msg: "item"},
		{name: "道具不存在", form: base("item_id", "999"), msg: "item"},
		{name: "數量 0", form: base("count", "0"), msg: "count"},
		{name: "不可堆疊超過 100", form: base("count", "101"), msg: "count"},
		{name: "超過堆疊上限", form: base("item_id", "40308", "count", "2000000001"), msg: "count"},
		{name: "強化過高", form: base("enchant", "21"), msg: "enchant"},
		{name: "負強化", form: base("enchant", "-1"), msg: "enchant"},
		{name: "道具不能強化", form: base("item_id", "3", "enchant", "1"), msg: "enchant"},
		{name: "祝福值亂填", form: base("bless", "128"), msg: "input"},
		{name: "倉庫類型亂填（血盟）", form: base("wh", "5"), msg: "input"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, msg := parseAdd(testItems, tt.form); msg != tt.msg {
				t.Fatalf("msg=%q want %q", msg, tt.msg)
			}
		})
	}
	// 「道具預設」沿用樣板的祝福狀態與充能次數
	req, msg := parseAdd(testItems, base("item_id", "40006", "wh", "4"))
	if msg != "" || req.Bless != 0 || req.Charge != 15 || req.Type != whElf || req.Stackable {
		t.Fatalf("req=%+v msg=%s", req, msg)
	}
}

type fakeWarehouse struct {
	got   []warehouseAdd
	stats []map[string]int64
	buffs []buffChange
	err   error
}

func (f *fakeWarehouse) add(_ context.Context, req warehouseAdd) error {
	f.got = append(f.got, req)
	return f.err
}

func newAddApp(t *testing.T, wh *fakeWarehouse) *app {
	t.Helper()
	a, err := newApp(slog.New(slog.DiscardHandler), config{AdminPassword: "s3cret"}, "test", nil, &gameData{items: testItems})
	if err != nil {
		t.Fatal(err)
	}
	a.owner = func(context.Context, int32) (character, error) {
		return character{ID: 7, Name: "角色", Account: "acc"}, nil
	}
	if wh != nil {
		a.writer = wh
	}
	return a
}

func postAdd(a *app, form url.Values, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/characters/7/warehouse", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for i := 0; i < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	return w
}

func TestAddToWarehouseRequiresPassword(t *testing.T) {
	form := url.Values{"item_id": {"1"}, "count": {"2"}, "enchant": {"3"}, "bless": {"1"}, "wh": {"3"}, "password": {"wrong"}}

	wh := &fakeWarehouse{}
	w := postAdd(newAddApp(t, wh), form)
	loc := w.Header().Get("Location")
	if w.Code != http.StatusSeeOther || !strings.Contains(loc, "msg=password") || len(wh.got) != 0 {
		t.Fatalf("密碼錯誤不可寫入 code=%d loc=%s writes=%d", w.Code, loc, len(wh.got))
	}
	if strings.Contains(loc, "wrong") {
		t.Fatal("密碼不可帶回網址")
	}

	form.Set("password", "s3cret")
	w = postAdd(newAddApp(t, wh), form)
	if loc := w.Header().Get("Location"); !strings.Contains(loc, "msg=ok") || !strings.HasSuffix(loc, "#warehouse") {
		t.Fatalf("loc=%s", loc)
	}
	want := warehouseAdd{Account: "acc", CharName: "角色", Type: 3, ItemID: 1, Count: 2, Enchant: 3, Bless: 1}
	if len(wh.got) != 1 || wh.got[0] != want {
		t.Fatalf("寫入內容=%+v", wh.got)
	}
}

func TestAddToWarehouseRejects(t *testing.T) {
	form := url.Values{"item_id": {"1"}, "count": {"1"}, "wh": {"3"}, "password": {"s3cret"}}

	if w := postAdd(newAddApp(t, nil), form); w.Code != http.StatusNotFound {
		t.Fatalf("未啟用時應 404，code=%d", w.Code)
	}
	wh := &fakeWarehouse{}
	if w := postAdd(newAddApp(t, wh), form, "Sec-Fetch-Site", "cross-site"); w.Code != http.StatusForbidden || len(wh.got) != 0 {
		t.Fatalf("跨站請求應被擋 code=%d", w.Code)
	}
	tooBig := &fakeWarehouse{err: errStackTooBig}
	if loc := postAdd(newAddApp(t, tooBig), form).Header().Get("Location"); !strings.Contains(loc, "msg=stack") {
		t.Fatalf("loc=%s", loc)
	}
}

func TestAddFormRendering(t *testing.T) {
	a := newAddApp(t, &fakeWarehouse{})
	page := buildCharacterPage(a.data, character{Name: "x", KnownSpells: []byte("[]")}, nil, nil, nil, nil, nil)
	render := func() string {
		var b strings.Builder
		if err := a.pages["character"].Execute(io.Writer(&b), view{Data: page}); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	if strings.Contains(render(), "admin.js") {
		t.Fatal("未啟用時不應出現表單")
	}
	page.ID = 7
	page.Add = a.newAddForm(url.Values{"msg": {"count"}, "item": {"1"}, "count": {"999"}, "wh": {"4"}})
	html := render()
	for _, want := range []string{`action="/characters/7/warehouse"`, `value="長劍"`, `value="999"`, `數量不正確`} {
		if !strings.Contains(html, want) {
			t.Fatalf("表單缺少 %s", want)
		}
	}
	if f := a.newAddForm(url.Values{"msg": {"<script>"}}); f.Message != "" {
		t.Fatal("未知訊息代碼不可顯示")
	}
}
