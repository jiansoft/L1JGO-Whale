package webui

// 封鎖 IP 的名單。遊戲伺服器會定期檢查，讓這些 IP 的連線斷線。
// 名單含有玩家的 IP，所以只在啟用管理功能時提供，也不經過唯讀的 store。

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/l1jgo/server/internal/ipban"
)

const (
	gmAccessLevel  = 200 // 與遊戲伺服器相同（docs/SETUP.md）
	maxReasonRunes = 100
	bannedByWeb    = "網頁後台"
)

var (
	errGMAddress = errors.New("GM 帳號也使用這個 IP")
	errNoLastIP  = errors.New("帳號沒有登入紀錄")
)

var ipBanMessages = map[string]string{
	"banned":   "已封鎖 IP，約 5 秒後生效。",
	"unbanned": "已解除封鎖，約 5 秒後生效。",
	"missing":  "這個 IP 沒有被封鎖，可能已經解除了。",
	"format":   ipban.ErrFormat.Error() + "。",
	"broad":    ipban.ErrTooBroad.Error() + "。",
	"gm":       "GM 帳號最後登入也是使用這個 IP，沒有封鎖。",
	"password": "管理密碼錯誤。",
	"failed":   "寫入失敗，詳見伺服器日誌。",
}

type ipBan struct {
	Prefix    netip.Prefix
	Reason    string
	BannedBy  string
	CreatedAt time.Time
}

func (b ipBan) IP() string { return ipban.Text(b.Prefix) }

type ipBansPage struct {
	Rows       []ipBan
	Message    string
	OK         bool
	Retry      bool   // 封鎖失敗：重新打開視窗並保留輸入
	IP, Reason string // 上次輸入的內容
}

func (w *pgWriter) ipBans(ctx context.Context) ([]ipBan, error) {
	rows, _ := w.pool.Query(ctx, `SELECT ip, reason, banned_by, created_at FROM ip_bans ORDER BY created_at DESC, ip`) // 錯誤由 CollectRows 回報
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ipBan])
}

func (w *pgWriter) banIP(ctx context.Context, ip netip.Prefix, reason string) error {
	return pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error { return banIP(ctx, tx, ip, reason) })
}

// banIP 封鎖一個 IP。GM 帳號最後登入也是這個 IP 時不封鎖：伺服器在 Docker 或代理後面時，
// 所有人的來源 IP 可能都相同，封鎖後誰都進不來。
func banIP(ctx context.Context, tx pgx.Tx, ip netip.Prefix, reason string) error {
	rows, _ := tx.Query(ctx, `SELECT a.ip FROM accounts a WHERE a.ip IS NOT NULL AND (a.access_level >= $1
		OR EXISTS (SELECT 1 FROM characters c WHERE c.account_name = a.name AND c.access_level >= $1))`, gmAccessLevel)
	gms, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	if slices.ContainsFunc(gms, ipban.List{ip}.Contains) {
		return errGMAddress
	}
	_, err = tx.Exec(ctx, `INSERT INTO ip_bans (ip, reason, banned_by) VALUES ($1, $2, $3)
		ON CONFLICT (ip) DO UPDATE SET reason = $2, banned_by = $3, created_at = NOW()`, ip, reason, bannedByWeb)
	return err
}

func (w *pgWriter) unbanIP(ctx context.Context, ip netip.Prefix) (bool, error) {
	tag, err := w.pool.Exec(ctx, `DELETE FROM ip_bans WHERE ip = $1`, ip)
	return tag.RowsAffected() > 0, err
}

func (a *app) ipBanList(ctx context.Context, r *http.Request) (string, view, error) {
	if a.writer == nil {
		return "", view{}, errNotFound
	}
	rows, err := a.writer.ipBans(ctx)
	if err != nil {
		return "", view{}, err
	}
	q := r.URL.Query()
	msg := q.Get("msg")
	ok := msg == "banned" || msg == "unbanned"
	return "ipbans", view{Title: "封鎖 IP", Nav: "ipbans", Data: ipBansPage{
		Rows: rows, Message: ipBanMessages[msg], OK: ok, Retry: !ok && q.Has("ip"), IP: q.Get("ip"), Reason: q.Get("reason"),
	}}, nil
}

// editIPBan 處理封鎖與解除，結束後回到名單頁。
func (a *app) editIPBan(w http.ResponseWriter, r *http.Request) {
	if !a.adminForm(w, r) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	form, back := r.PostForm, url.Values{}
	ban := form.Get("ban") == "1"
	msg := "password"
	if a.checkAdminPassword(form.Get("password")) {
		msg = a.writeIPBan(ctx, form, ban, r.RemoteAddr)
	} else {
		a.logger.Warn("封鎖 IP：密碼錯誤", "remote", r.RemoteAddr)
	}
	if back.Set("msg", msg); ban && msg != "banned" { // 沒有封鎖成功：保留輸入
		back.Set("ip", form.Get("ip"))
		back.Set("reason", form.Get("reason"))
	}
	http.Redirect(w, r, "/ipbans?"+back.Encode(), http.StatusSeeOther)
}

// writeIPBan 回傳 ipBanMessages 的鍵。
func (a *app) writeIPBan(ctx context.Context, form url.Values, ban bool, remote string) string {
	ip, err := ipban.Parse(form.Get("ip"))
	switch {
	case errors.Is(err, ipban.ErrTooBroad):
		return "broad"
	case err != nil:
		return "format"
	}
	msg := "banned"
	if ban {
		err = a.writer.banIP(ctx, ip, trimReason(form.Get("reason")))
	} else {
		msg = "unbanned"
		var removed bool
		if removed, err = a.writer.unbanIP(ctx, ip); err == nil && !removed {
			return "missing"
		}
	}
	switch {
	case errors.Is(err, errGMAddress):
		return "gm"
	case err != nil:
		a.logger.Error("更新封鎖的 IP 失敗", "ip", ip, "err", err)
		return "failed"
	}
	a.logger.Info("更新封鎖的 IP", "ip", ip, "banned", ban, "remote", remote)
	return msg
}

func trimReason(s string) string {
	runes := []rune(strings.TrimSpace(s))
	return string(runes[:min(len(runes), maxReasonRunes)])
}
