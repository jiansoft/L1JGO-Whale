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

func (f *fakeWarehouse) setBanned(_ context.Context, account string, banned, withIP bool) error {
	if f.err == nil {
		f.bans = append(f.bans, banChange{account, banned, withIP})
	}
	return f.err
}

type banChange struct {
	Account        string
	Banned, WithIP bool
}

func postBan(a *app, form url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/characters/7/ban", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	return w
}

func TestEditBan(t *testing.T) {
	for _, tt := range []struct {
		name, ban, withIP, password string
		err                         error
		msg                         string
		want                        []banChange
	}{
		{"封鎖", "1", "", "s3cret", nil, "banned", []banChange{{"acc", true, false}}},
		{"連同 IP 封鎖", "1", "1", "s3cret", nil, "bannedip", []banChange{{"acc", true, true}}},
		{"解除", "0", "1", "s3cret", nil, "unbanned", []banChange{{"acc", false, false}}},
		{"密碼錯誤", "1", "", "wrong", nil, "password", nil},
		{"資料庫錯誤", "1", "", "s3cret", errors.New("db"), "failed", nil},
		{"沒有登入紀錄", "1", "1", "s3cret", errNoLastIP, "noip", nil},
		{"GM 的 IP", "1", "1", "s3cret", errGMAddress, "gm", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			wh := &fakeWarehouse{err: tt.err}
			w := postBan(newAddApp(t, wh), url.Values{"ban": {tt.ban}, "with_ip": {tt.withIP}, "password": {tt.password}})
			if loc := w.Header().Get("Location"); w.Code != http.StatusSeeOther || loc != "/characters/7?kmsg="+tt.msg {
				t.Fatalf("code=%d loc=%s", w.Code, loc)
			}
			if len(wh.bans) != len(tt.want) || len(tt.want) > 0 && wh.bans[0] != tt.want[0] {
				t.Fatalf("寫入 %v，應為 %v", wh.bans, tt.want)
			}
			if f := newBanForm(url.Values{"kmsg": {tt.msg}}); f.Message == "" || f.OK != (tt.want != nil) {
				t.Fatalf("說明文字 %+v", f)
			}
		})
	}
	if w := postBan(newAddApp(t, nil), url.Values{}); w.Code != http.StatusNotFound {
		t.Fatalf("沒有啟用管理功能 code=%d", w.Code)
	}
	a := newAddApp(t, &fakeWarehouse{})
	a.owner = func(context.Context, int32) (character, error) { return character{}, pgx.ErrNoRows }
	if w := postBan(a, url.Values{"password": {"s3cret"}}); w.Code != http.StatusNotFound {
		t.Fatalf("角色不存在 code=%d", w.Code)
	}
}
