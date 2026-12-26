package webui

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

var testItems = map[int32]itemTemplate{
	1:     {ItemID: 1, Name: "長劍", Category: "weapon", InvGfx: 10, Bless: 1},
	2:     {ItemID: 2, Name: "銀長劍", Category: "weapon", Bless: 1},
	3:     {ItemID: 3, Name: "長劍製作書", Category: "etc", InvGfx: 11, Bless: 1},
	40308: {ItemID: 40308, Name: "金幣", Category: "etc", InvGfx: 12, Bless: 1},
	40006: {ItemID: 40006, Name: "松木魔杖", Category: "weapon", MaxChargeCount: 15, Bless: 0},
	20383: {ItemID: 20383, Name: "軍馬頭盔", Category: "armor", Bless: 0},
}

func TestSearchItems(t *testing.T) {
	hasIcon := func(gfx int32) bool { return gfx != 0 }
	names := func(q string) string {
		var out []string
		for _, h := range searchItems(testItems, q, "", hasIcon) {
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
	if got := searchItems(many, "藥", "", hasIcon); len(got) != searchLimit || got[0].ID != 0 {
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
	got         []warehouseAdd
	removed     []int32
	removedFrom string
	bagRemoved  []int32
	bagChar     int32
	bagN        int64
	removeN     int64
	stats       []map[string]int64
	buffs       []buffChange
	lost        lostItem
	bans        []banChange
	ips         []ipBan
	unbanned    []netip.Prefix
	err         error
}

func (f *fakeWarehouse) add(_ context.Context, reqs []warehouseAdd) error {
	f.got = append(f.got, reqs...)
	return f.err
}

func (f *fakeWarehouse) remove(_ context.Context, account string, ids []int32) (int64, error) {
	f.removed = append(f.removed, ids...)
	f.removedFrom = account
	return f.removeN, f.err
}

func (f *fakeWarehouse) removeBag(_ context.Context, charID int32, ids []int32) (int64, error) {
	f.bagRemoved = append(f.bagRemoved, ids...)
	f.bagChar = charID
	return f.bagN, f.err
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

func TestParseAddBatch(t *testing.T) {
	form := url.Values{
		"item_id": {"1", "40308", "3"}, "count": {"1", "500", "2"},
		"enchant": {"7", "0", "0"}, "bless": {"", "1", "0"}, "wh": {"4"},
	}
	reqs, msg := parseAddBatch(testItems, form)
	if msg != "" || len(reqs) != 3 {
		t.Fatalf("reqs=%+v msg=%s", reqs, msg)
	}
	if reqs[0].Enchant != 7 || reqs[1].Count != 500 || !reqs[1].Stackable || reqs[2].Bless != 0 || reqs[2].Type != whElf {
		t.Fatalf("內容不對 %+v", reqs)
	}

	// 單筆可省略 enchant／bless（舊表單）
	one, msg := parseAddBatch(testItems, url.Values{"item_id": {"1"}, "count": {"1"}, "wh": {"3"}})
	if msg != "" || len(one) != 1 || one[0].Bless != 1 {
		t.Fatalf("單筆 %+v %s", one, msg)
	}

	many := url.Values{"wh": {"3"}}
	for range maxBatch + 1 {
		many.Add("item_id", "1")
		many.Add("count", "1")
	}
	cases := []struct {
		name string
		form url.Values
		want string
	}{
		{"沒有道具", url.Values{"wh": {"3"}}, "item"},
		{"超過上限", many, "batch"},
		{"欄位數量不一致", url.Values{"item_id": {"1", "2"}, "count": {"1"}, "wh": {"3"}}, "input"},
		{"其中一筆道具不存在", url.Values{"item_id": {"1", "999"}, "count": {"1", "1"}, "wh": {"3"}}, "item"},
		{"其中一筆數量超限", url.Values{"item_id": {"1", "2"}, "count": {"1", "101"}, "wh": {"3"}}, "count"},
		{"倉庫種類錯誤", url.Values{"item_id": {"1"}, "count": {"1"}, "wh": {"5"}}, "input"},
	}
	for _, c := range cases {
		if got, msg := parseAddBatch(testItems, c.form); msg != c.want || got != nil {
			t.Errorf("%s: msg=%q want %q", c.name, msg, c.want)
		}
	}
}

func TestAddToWarehouseBatchJSON(t *testing.T) {
	wh := &fakeWarehouse{}
	a := newAddApp(t, wh)
	form := url.Values{
		"item_id": {"1", "40308"}, "count": {"1", "100"}, "enchant": {"3", "0"}, "bless": {"", ""},
		"wh": {"3"}, "password": {"s3cret"},
	}
	w := postAdd(a, form, "Accept", "application/json")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ok":true`) || len(wh.got) != 2 {
		t.Fatalf("code=%d body=%s writes=%d", w.Code, w.Body, len(wh.got))
	}
	if wh.got[0].Account != "acc" || wh.got[1].Account != "acc" || wh.got[1].Count != 100 {
		t.Fatalf("內容 %+v", wh.got)
	}

	// 錯誤時回傳訊息，且完全沒有寫入
	wh = &fakeWarehouse{}
	a = newAddApp(t, wh)
	form.Set("password", "wrong")
	w = postAdd(a, form, "Accept", "application/json")
	if !strings.Contains(w.Body.String(), `"ok":false`) || !strings.Contains(w.Body.String(), "密碼") || len(wh.got) != 0 {
		t.Fatalf("body=%s writes=%d", w.Body, len(wh.got))
	}
}

func postRemove(a *app, form url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/characters/7/warehouse/delete", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	return w
}

func TestRemoveFromWarehouse(t *testing.T) {
	loc := func(w *httptest.ResponseRecorder) string { return w.Header().Get("Location") }

	wh := &fakeWarehouse{removeN: 2}
	w := postRemove(newAddApp(t, wh), url.Values{"row": {"11", "12", "11"}, "password": {"s3cret"}})
	if l := loc(w); w.Code != http.StatusSeeOther || !strings.Contains(l, "msg=removed") || !strings.Contains(l, "act=del") {
		t.Fatalf("code=%d loc=%s", w.Code, l)
	}
	if len(wh.removed) != 2 || wh.removed[0] != 11 || wh.removed[1] != 12 || wh.removedFrom != "acc" {
		t.Fatalf("重複的編號應去重 removed=%v from=%s", wh.removed, wh.removedFrom)
	}

	cases := []struct {
		name string
		form url.Values
		n    int64
		want string
	}{
		{"密碼錯誤", url.Values{"row": {"1"}, "password": {"nope"}}, 1, "msg=password"},
		{"沒勾選", url.Values{"password": {"s3cret"}}, 1, "msg=nothing"},
		{"編號不是數字", url.Values{"row": {"x"}, "password": {"s3cret"}}, 1, "msg=input"},
		{"編號為零", url.Values{"row": {"0"}, "password": {"s3cret"}}, 1, "msg=input"},
		{"已不在倉庫", url.Values{"row": {"5"}, "password": {"s3cret"}}, 0, "msg=missing"},
	}
	for _, c := range cases {
		wh := &fakeWarehouse{removeN: c.n}
		w := postRemove(newAddApp(t, wh), c.form)
		if !strings.Contains(loc(w), c.want) || !strings.Contains(loc(w), "act=del") {
			t.Errorf("%s: loc=%s want %s", c.name, loc(w), c.want)
		}
		if c.want != "msg=missing" && len(wh.removed) != 0 {
			t.Errorf("%s: 不應呼叫刪除 removed=%v", c.name, wh.removed)
		}
	}

	if w := postRemove(newAddApp(t, nil), url.Values{"row": {"1"}, "password": {"s3cret"}}); w.Code != http.StatusNotFound {
		t.Fatalf("未啟用時應 404，code=%d", w.Code)
	}
	tooMany := url.Values{"password": {"s3cret"}}
	for i := 1; i <= maxRemove+1; i++ {
		tooMany.Add("row", strconv.Itoa(i))
	}
	if l := loc(postRemove(newAddApp(t, &fakeWarehouse{}), tooMany)); !strings.Contains(l, "msg=batch") {
		t.Fatalf("超過上限 loc=%s", l)
	}
	failing := &fakeWarehouse{err: errors.New("db down"), removeN: 1}
	if l := loc(postRemove(newAddApp(t, failing), url.Values{"row": {"1"}, "password": {"s3cret"}})); !strings.Contains(l, "msg=failed") {
		t.Fatalf("寫入失敗 loc=%s", l)
	}
}

func TestWarehouseDeleteRendering(t *testing.T) {
	a := newAddApp(t, &fakeWarehouse{})
	page := buildCharacterPage(a.data, character{Name: "x", KnownSpells: []byte("[]")}, nil,
		[]warehouseRow{{ID: 41, Type: 3, ItemID: 1, Count: 1, Bless: 1}}, nil, nil, nil)
	page.ID = 7
	render := func() string {
		var b strings.Builder
		if err := a.pages["character"].Execute(io.Writer(&b), view{Data: page}); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	if strings.Contains(render(), "warehouse/delete") {
		t.Fatal("未啟用管理功能時不應出現刪除表單")
	}
	page.Add = a.newAddForm(url.Values{"msg": {"nothing"}, "act": {"del"}})
	html := render()
	for _, want := range []string{`name="row" value="41"`, `form="del-form"`, `action="/characters/7/warehouse/delete"`, `data-del-all`, "請先勾選要刪除的道具"} {
		if !strings.Contains(html, want) {
			t.Fatalf("缺少 %s", want)
		}
	}
	if strings.Contains(html, `id="add-dlg" aria-labelledby="add-title" data-open`) {
		t.Fatal("刪除的錯誤訊息不應重新打開新增視窗")
	}
	if ok := a.newAddForm(url.Values{"msg": {"removed"}, "act": {"del"}}); !ok.OK {
		t.Fatal("刪除成功應顯示成功訊息")
	}
}

// 一般、祝福、詛咒版本同名：查詢結果要能分辨，否則搜「瞬間」會出現三個一樣的選項。
func TestSearchItemsLabelsBlessVariants(t *testing.T) {
	items := map[int32]itemTemplate{
		40100:  {ItemID: 40100, Name: "瞬間移動卷軸", Category: "etc", Bless: 1},
		140100: {ItemID: 140100, Name: "瞬間移動卷軸", Category: "etc", Bless: 0},
		240100: {ItemID: 240100, Name: "瞬間移動卷軸", Category: "etc", Bless: 2},
	}
	got := map[int32]string{}
	for _, h := range searchItems(items, "瞬間", "", func(int32) bool { return false }) {
		got[h.ID] = h.Bless
	}
	if len(got) != 3 || got[40100] != "" || got[140100] != "祝福" || got[240100] != "詛咒" {
		t.Fatalf("標籤=%v", got)
	}
}

func postBagRemove(a *app, form url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/characters/7/bag/delete", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	return w
}

func TestRemoveFromBag(t *testing.T) {
	loc := func(w *httptest.ResponseRecorder) string { return w.Header().Get("Location") }

	wh := &fakeWarehouse{bagN: 2}
	w := postBagRemove(newAddApp(t, wh), url.Values{"row": {"11", "12", "11"}, "password": {"s3cret"}})
	if l := loc(w); w.Code != http.StatusSeeOther || !strings.Contains(l, "msg=bagremoved") || !strings.Contains(l, "act=bagdel") || !strings.HasSuffix(l, "#bag") {
		t.Fatalf("code=%d loc=%s", w.Code, l)
	}
	if len(wh.bagRemoved) != 2 || wh.bagChar != 7 || len(wh.removed) != 0 {
		t.Fatalf("應去重並只動背包 bag=%v char=%d wh=%v", wh.bagRemoved, wh.bagChar, wh.removed)
	}

	cases := []struct {
		name string
		form url.Values
		n    int64
		err  error
		want string
	}{
		{"密碼錯誤", url.Values{"row": {"1"}, "password": {"nope"}}, 1, nil, "msg=password"},
		{"沒勾選", url.Values{"password": {"s3cret"}}, 1, nil, "msg=nothing"},
		{"編號不是數字", url.Values{"row": {"x"}, "password": {"s3cret"}}, 1, nil, "msg=input"},
		{"已不在背包", url.Values{"row": {"5"}, "password": {"s3cret"}}, 0, nil, "msg=bagmissing"},
		{"角色在線", url.Values{"row": {"5"}, "password": {"s3cret"}}, 1, errOnline, "msg=online"},
		{"寫入失敗", url.Values{"row": {"5"}, "password": {"s3cret"}}, 1, errors.New("db down"), "msg=failed"},
	}
	for _, c := range cases {
		wh := &fakeWarehouse{bagN: c.n, err: c.err}
		w := postBagRemove(newAddApp(t, wh), c.form)
		if !strings.Contains(loc(w), c.want) || !strings.Contains(loc(w), "act=bagdel") {
			t.Errorf("%s: loc=%s want %s", c.name, loc(w), c.want)
		}
		if (c.want == "msg=password" || c.want == "msg=nothing" || c.want == "msg=input") && len(wh.bagRemoved) != 0 {
			t.Errorf("%s: 不應呼叫刪除", c.name)
		}
	}
	if w := postBagRemove(newAddApp(t, nil), url.Values{"row": {"1"}, "password": {"s3cret"}}); w.Code != http.StatusNotFound {
		t.Fatalf("未啟用時應 404，code=%d", w.Code)
	}
}

func TestBagDeleteRendering(t *testing.T) {
	a := newAddApp(t, &fakeWarehouse{})
	build := func(online bool) characterPage {
		page := buildCharacterPage(a.data, character{Name: "x", Online: online, KnownSpells: []byte("[]")},
			[]itemRow{{ID: 31, ItemID: 1, Count: 1}, {ID: 32, ItemID: 2, Count: 1, Equipped: true, Slot: 2}}, nil, nil, nil, nil)
		page.ID = 7
		return page
	}
	render := func(page characterPage) string {
		var b strings.Builder
		if err := a.pages["character"].Execute(io.Writer(&b), view{Data: page}); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	if strings.Contains(render(build(false)), "bag/delete") {
		t.Fatal("未啟用管理功能時不應出現背包刪除表單")
	}

	page := build(false)
	page.Add = a.newAddForm(url.Values{"msg": {"nothing"}, "act": {"bagdel"}})
	html := render(page)
	for _, want := range []string{`name="row" value="31"`, `form="bag-del-form"`, `action="/characters/7/bag/delete"`, `data-del-all="bag"`, "請先勾選要刪除的道具"} {
		if !strings.Contains(html, want) {
			t.Fatalf("缺少 %s", want)
		}
	}
	if strings.Contains(html, `value="32"`) {
		t.Fatal("裝備中的道具不在背包，不可勾選")
	}
	if strings.Count(html, "請先勾選要刪除的道具") != 1 {
		t.Fatal("背包的訊息不應同時出現在倉庫區塊")
	}

	page = build(true)
	page.Add = a.newAddForm(url.Values{})
	html = render(page)
	if strings.Contains(html, `form="bag-del-form"`) || !strings.Contains(html, "才能刪除背包道具") {
		t.Fatal("角色在線時不應能勾選，並要說明原因")
	}
	if ok := a.newAddForm(url.Values{"msg": {"bagremoved"}, "act": {"bagdel"}}); !ok.OK || !ok.Bag {
		t.Fatal("刪除成功應顯示成功訊息")
	}
}
