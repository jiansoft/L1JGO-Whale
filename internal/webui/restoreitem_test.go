package webui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func (f *fakeWarehouse) restoreFlow(_ context.Context, owner character, _ int64, build func(lostItem) (warehouseAdd, error)) error {
	if f.err != nil {
		return f.err
	}
	req, err := build(f.lost)
	if err != nil {
		return err
	}
	req.Account, req.CharName = owner.Account, owner.Name
	f.got = append(f.got, req)
	return nil
}

func TestRestoreRequest(t *testing.T) {
	for _, tt := range []struct {
		name string
		lost lostItem
		want warehouseAdd
		msg  string
	}{
		{name: "武器保留強化值", lost: lostItem{ItemID: 1, Count: 1, Enchant: 9}, want: warehouseAdd{Type: whPersonal, ItemID: 1, Count: 1, Enchant: 9, Bless: testItems[1].Bless}},
		{name: "使用次數用預設值", lost: lostItem{ItemID: 40006, Count: 1}, want: warehouseAdd{Type: whPersonal, ItemID: 40006, Count: 1, Charge: 15}},
		{name: "軍馬頭盔可以戴 50 次", lost: lostItem{ItemID: horseHelmet, Count: 1}, want: warehouseAdd{Type: whPersonal, ItemID: horseHelmet, Count: 1, Charge: 50}},
		{name: "金幣整疊", lost: lostItem{ItemID: 40308, Count: maxStack}, want: warehouseAdd{Type: whPersonal, ItemID: 40308, Count: maxStack, Bless: testItems[40308].Bless, Stackable: true}},
		{name: "金幣超過上限", lost: lostItem{ItemID: 40308, Count: maxStack + 1}, msg: "count"},
		{name: "不可堆疊的太多", lost: lostItem{ItemID: 1, Count: maxPerAdd + 1}, msg: "count"},
		{name: "道具已移除", lost: lostItem{ItemID: 999, Count: 1}, msg: "item"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got, msg := restoreRequest(testItems, tt.lost); got != tt.want || msg != tt.msg {
				t.Fatalf("got=%+v msg=%q，應為 %+v %q", got, msg, tt.want, tt.msg)
			}
		})
	}
}

func postRestore(a *app, form url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/characters/7/itemflow/restore", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	return w
}

func TestRestoreItem(t *testing.T) {
	sword := lostItem{ItemID: 1, Count: 1, Enchant: 5}
	for _, tt := range []struct {
		name     string
		wh       fakeWarehouse
		flow     string
		password string
		msg      string
		writes   int
	}{
		{"成功", fakeWarehouse{lost: sword}, "12", "s3cret", msgFlowRestored, 1},
		{"密碼錯誤", fakeWarehouse{lost: sword}, "12", "wrong", "password", 0},
		{"編號錯誤", fakeWarehouse{lost: sword}, "abc", "s3cret", "input", 0},
		{"補回過", fakeWarehouse{err: errAlreadyRestored}, "12", "s3cret", "gone", 0},
		{"倉庫堆疊滿了", fakeWarehouse{err: errStackTooBig}, "12", "s3cret", "stack", 0},
		{"資料庫錯誤", fakeWarehouse{err: errors.New("db")}, "12", "s3cret", "failed", 0},
		{"道具已移除", fakeWarehouse{lost: lostItem{ItemID: 999, Count: 1}}, "12", "s3cret", "item", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := postRestore(newAddApp(t, &tt.wh), url.Values{"flow": {tt.flow}, "password": {tt.password}, "q": {"劍"}})
			loc, err := url.Parse(w.Header().Get("Location"))
			if err != nil || w.Code != http.StatusSeeOther {
				t.Fatalf("code=%d err=%v", w.Code, err)
			}
			if got := loc.Query(); got.Get("msg") != tt.msg || got.Get("q") != "劍" || got.Has("password") || loc.Path != "/characters/7/itemflow" {
				t.Fatalf("loc=%s，應為 msg=%s", loc, tt.msg)
			}
			if restoreMessages[tt.msg] == "" {
				t.Fatalf("%s 沒有說明文字", tt.msg)
			}
			if len(tt.wh.got) != tt.writes {
				t.Fatalf("寫入 %d 次，應為 %d", len(tt.wh.got), tt.writes)
			}
		})
	}
}

func TestRestoreItemRejects(t *testing.T) {
	form := url.Values{"flow": {"12"}, "password": {"s3cret"}}
	if w := postRestore(newAddApp(t, nil), form); w.Code != http.StatusNotFound {
		t.Fatalf("沒有啟用管理功能 code=%d", w.Code)
	}
	a := newAddApp(t, &fakeWarehouse{})
	a.owner = func(context.Context, int32) (character, error) { return character{}, pgx.ErrNoRows }
	if w := postRestore(a, form); w.Code != http.StatusNotFound {
		t.Fatalf("角色不存在 code=%d", w.Code)
	}
}

// 補回失敗時紀錄不可被標成已補回；別的角色的紀錄與增加的紀錄都不能補。
func TestPGRestoreFlow(t *testing.T) {
	ctx := t.Context()
	pool := testPool(t)
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO accounts (name, password_hash, online) VALUES ('acc', '', TRUE)`)
	exec(`INSERT INTO item_flow (id, created_at, char_id, char_name, obj_id, item_id, item_name, delta, count_after, enchant_lvl, reason) VALUES
		(1, NOW(), 1, 'x', 501, 1, '劍', -1, 0, 9, '強化失敗消失'), (2, NOW(), 1, 'x', 502, 1, '劍', 1, 1, 0, '撿起'),
		(3, NOW(), 2, 'y', 503, 1, '劍', -1, 0, 0, '丟棄'), (4, NOW(), 1, 'x', 504, 40308, '金幣', -100, 0, 0, '丟棄')`)
	exec(`INSERT INTO warehouse_items (account_name, char_name, wh_type, item_id, count, bless) VALUES ('acc', 'x', 3, 40308, 2000000000, 1)`)

	w := &pgWriter{pool: pool}
	owner := character{ID: 1, Name: "x", Account: "acc"}
	build := func(lost lostItem) (warehouseAdd, error) {
		return warehouseAdd{Type: whPersonal, ItemID: lost.ItemID, Count: int32(lost.Count), Enchant: lost.Enchant, Bless: 1, Stackable: lost.ItemID == 40308}, nil
	}
	reject := func(lostItem) (warehouseAdd, error) { return warehouseAdd{}, rejected("item") }
	for _, tt := range []struct {
		name  string
		id    int64
		build func(lostItem) (warehouseAdd, error)
		want  error
	}{
		{"道具不符合條件", 1, reject, rejected("item")},
		{"被拒絕後仍可補回", 1, build, nil},
		{"不能補兩次", 1, build, errAlreadyRestored},
		{"增加的紀錄", 2, build, errAlreadyRestored},
		{"別的角色", 3, build, errAlreadyRestored},
		{"倉庫堆疊滿了", 4, build, errStackTooBig},
		{"不存在", 99, build, errAlreadyRestored},
	} {
		if err := w.restoreFlow(ctx, owner, tt.id, tt.build); !errors.Is(err, tt.want) {
			t.Fatalf("%s：%v，應為 %v", tt.name, err, tt.want)
		}
	}
	var marked, swords, enchant int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM item_flow WHERE restored_at IS NOT NULL),
		count(*), max(enchant_lvl) FROM warehouse_items WHERE item_id = 1 AND account_name = 'acc' AND wh_type = 3`).Scan(&marked, &swords, &enchant); err != nil {
		t.Fatal(err)
	}
	if marked != 1 || swords != 1 || enchant != 9 {
		t.Fatalf("已標記 %d 筆，倉庫 %d 把，強化 %d", marked, swords, enchant)
	}
	exec(`ALTER TABLE item_flow RENAME TO item_flow_gone`)
	if err := w.restoreFlow(ctx, owner, 4, build); err == nil || errors.Is(err, errAlreadyRestored) {
		t.Fatalf("資料庫錯誤要回報 err=%v", err)
	}
}
