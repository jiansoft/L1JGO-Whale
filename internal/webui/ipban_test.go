package webui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/persist"
)

func (f *fakeWarehouse) ipBans(context.Context) ([]ipBan, error) { return f.ips, f.err }

func (f *fakeWarehouse) banIP(_ context.Context, ip netip.Prefix, reason string) error {
	if f.err == nil {
		f.ips = append(f.ips, ipBan{Prefix: ip, Reason: reason})
	}
	return f.err
}

func (f *fakeWarehouse) unbanIP(_ context.Context, ip netip.Prefix) (bool, error) {
	n := len(f.ips)
	f.ips = slices.DeleteFunc(f.ips, func(b ipBan) bool { return b.Prefix == ip })
	return len(f.ips) < n, f.err
}

func postIPBan(a *app, form url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/ipbans", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	return w
}

func getIPBans(a *app, query string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/ipbans"+query, nil))
	return w
}

func TestEditIPBan(t *testing.T) {
	listed := ipBan{Prefix: netip.MustParsePrefix("9.9.9.9/32")}
	for _, tt := range []struct {
		name, ban, ip, password string
		err                     error
		msg                     string
		want                    []string // 送出後的名單
	}{
		{"封鎖", "1", "1.2.3.4", "s3cret", nil, "banned", []string{"9.9.9.9", "1.2.3.4"}},
		{"封鎖整段", "1", "1.2.3.*", "s3cret", nil, "banned", []string{"9.9.9.9", "1.2.3.0/24"}},
		{"解除", "", "9.9.9.9", "s3cret", nil, "unbanned", nil},
		{"沒有被封鎖", "", "1.2.3.4", "s3cret", nil, "missing", []string{"9.9.9.9"}},
		{"格式錯誤", "1", "壞人", "s3cret", nil, "format", []string{"9.9.9.9"}},
		{"範圍太大", "1", "1.*", "s3cret", nil, "broad", []string{"9.9.9.9"}},
		{"密碼錯誤", "1", "1.2.3.4", "wrong", nil, "password", []string{"9.9.9.9"}},
		{"GM 的 IP", "1", "1.2.3.4", "s3cret", errGMAddress, "gm", []string{"9.9.9.9"}},
		{"資料庫錯誤", "1", "1.2.3.4", "s3cret", errors.New("db"), "failed", []string{"9.9.9.9"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			wh := &fakeWarehouse{ips: []ipBan{listed}, err: tt.err}
			a := newAddApp(t, wh)
			w := postIPBan(a, url.Values{"ban": {tt.ban}, "ip": {tt.ip}, "reason": {" 外掛 "}, "password": {tt.password}})
			loc, err := url.Parse(w.Header().Get("Location"))
			if err != nil || w.Code != http.StatusSeeOther || loc.Path != "/ipbans" || loc.Query().Get("msg") != tt.msg {
				t.Fatalf("code=%d loc=%v %v", w.Code, loc, err)
			}
			var got []string
			for _, b := range wh.ips {
				got = append(got, b.IP())
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("名單 %v，應為 %v", got, tt.want)
			}

			// 回到名單頁：看得到說明；封鎖失敗時視窗保留輸入的內容
			wh.err = nil
			body := getIPBans(a, "?"+loc.RawQuery).Body.String()
			retry := tt.ban == "1" && tt.msg != "banned"
			if !strings.Contains(body, ipBanMessages[tt.msg]) || strings.Contains(body, "data-open") != retry ||
				strings.Contains(body, `value="`+tt.ip+`"`) != retry {
				t.Fatalf("重新打開視窗應為 %v：%s", retry, body[strings.Index(body, "<main>"):])
			}
		})
	}
}

func TestIPBansNeedAdmin(t *testing.T) {
	a := newAddApp(t, nil)
	if w := getIPBans(a, ""); w.Code != http.StatusNotFound {
		t.Fatalf("沒有啟用管理功能 code=%d", w.Code)
	}
	if w := postIPBan(a, url.Values{"password": {"s3cret"}}); w.Code != http.StatusNotFound {
		t.Fatalf("沒有啟用管理功能 code=%d", w.Code)
	}
	if w := getIPBans(newAddApp(t, &fakeWarehouse{err: errors.New("db")}), ""); w.Code != http.StatusInternalServerError {
		t.Fatalf("查詢失敗 code=%d", w.Code)
	}
	if got := trimReason(" " + strings.Repeat("字", maxReasonRunes+5)); len([]rune(got)) != maxReasonRunes {
		t.Fatalf("原因長度 %d", len([]rune(got)))
	}
}

// 真的寫進資料庫：封鎖帳號時一併封鎖最後登入的 IP；IP 不能封鎖時，帳號也不變。
func TestIPBanWriter(t *testing.T) {
	dsn, db := testSchemaDSN(t)
	ctx := t.Context()
	w, err := newPGWriter(ctx, dsn)
	if err != nil {
		t.Fatal("連線失敗")
	}
	t.Cleanup(w.pool.Close)
	accounts, chars := persist.NewAccountRepo(db), persist.NewCharacterRepo(db)
	for name, ip := range map[string]string{"bad": "1.2.3.4:50001", "never": "", "boss": "9.9.9.9:50001", "gmchar": "8.8.8.8:50001", "neighbor": "9.9.9.9:50002"} {
		if _, err := accounts.Create(ctx, name, "pw-123456", ip, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := chars.Create(ctx, &persist.CharacterRow{AccountName: "gmchar", Name: "管理角色", Level: 1}); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{`UPDATE accounts SET access_level = 200 WHERE name = 'boss'`, `UPDATE characters SET access_level = 200`} {
		if _, err := db.Pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	banned := func(account string) bool {
		t.Helper()
		row, err := accounts.Load(ctx, account)
		if err != nil {
			t.Fatal(err)
		}
		return row.Banned
	}

	if err := w.setBanned(ctx, "bad", true, true); err != nil || !banned("bad") {
		t.Fatalf("連同 IP 封鎖 %v", err)
	}
	if err := w.setBanned(ctx, "never", true, true); !errors.Is(err, errNoLastIP) || banned("never") {
		t.Fatalf("沒有登入紀錄時不可封鎖 %v", err)
	}
	if err := w.setBanned(ctx, "neighbor", true, true); !errors.Is(err, errGMAddress) || banned("neighbor") {
		t.Fatalf("和 GM 相同 IP 時不可封鎖 %v", err)
	}
	if err := w.setBanned(ctx, "neighbor", true, false); err != nil || !banned("neighbor") {
		t.Fatalf("只封鎖帳號 %v", err)
	}
	if err := w.banIP(ctx, netip.MustParsePrefix("8.8.8.0/24"), ""); !errors.Is(err, errGMAddress) {
		t.Fatalf("GM 角色的 IP 不可封鎖 %v", err)
	}
	segment := netip.MustParsePrefix("5.6.7.0/24")
	for _, reason := range []string{"第一次", "第二次"} {
		if err := w.banIP(ctx, segment, reason); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := w.ipBans(ctx)
	if err != nil || len(rows) != 2 || rows[0].IP() != "5.6.7.0/24" || rows[0].Reason != "第二次" || rows[1].Reason != "帳號 bad" || rows[1].BannedBy != bannedByWeb {
		t.Fatalf("名單 %+v %v", rows, err)
	}
	for _, want := range []bool{true, false} {
		if removed, err := w.unbanIP(ctx, segment); err != nil || removed != want {
			t.Fatalf("解除=%v %v，應為 %v", removed, err, want)
		}
	}

	if _, err := db.Pool.Exec(ctx, `ALTER TABLE characters RENAME TO characters_gone`); err != nil {
		t.Fatal(err)
	}
	if err := w.banIP(ctx, segment, ""); err == nil {
		t.Fatal("查詢 GM 失敗時不可封鎖")
	}
}
