package webui

// 封鎖與解除封鎖角色所屬的帳號。遊戲伺服器會定期檢查，讓線上的帳號斷線。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/l1jgo/server/internal/ipban"
)

var banMessages = map[string]string{
	"banned":   "已封鎖帳號。如果正在線上，幾秒內會被斷線。",
	"bannedip": "已封鎖帳號與最後登入的 IP。如果正在線上，幾秒內會被斷線。",
	"unbanned": "已解除封鎖，可以重新登入。",
	"noip":     "這個帳號沒有登入紀錄，找不到 IP，沒有封鎖任何東西。",
	"gm":       "GM 帳號最後登入也是使用這個 IP，沒有封鎖任何東西。要封鎖帳號的話，請不要勾選「一併封鎖 IP」。",
	"password": "管理密碼錯誤。",
	"failed":   "寫入失敗，詳見伺服器日誌。",
}

// banForm 是角色頁上的封鎖表單。
type banForm struct {
	Message string
	OK      bool
}

func newBanForm(q url.Values) *banForm {
	msg := q.Get("kmsg")
	return &banForm{Message: banMessages[msg], OK: msg == "banned" || msg == "bannedip" || msg == "unbanned"}
}

// setBanned 更新帳號的封鎖狀態；withIP 會一併封鎖最後登入的 IP，IP 不能封鎖時帳號也不變。
func (w *pgWriter) setBanned(ctx context.Context, account string, banned, withIP bool) error {
	return pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		var last string
		err := tx.QueryRow(ctx, `UPDATE accounts SET banned = $2 WHERE name = $1 RETURNING COALESCE(ip, '')`, account, banned).Scan(&last)
		if err != nil || !withIP {
			return err
		}
		ip, ok := ipban.FromAddr(last)
		if !ok {
			return errNoLastIP
		}
		return banIP(ctx, tx, ip, "帳號 "+account)
	})
}

func (a *app) editBan(w http.ResponseWriter, r *http.Request) {
	charID, ok := a.adminRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var msg string
	if !a.checkAdminPassword(r.PostForm.Get("password")) {
		a.logger.Warn("封鎖帳號：密碼錯誤", "remote", r.RemoteAddr)
		msg = "password"
	} else if msg = a.writeBan(ctx, charID, r.PostForm.Get("ban") == "1", r.PostForm.Get("with_ip") == "1", r.RemoteAddr); msg == "" {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/characters/%d?kmsg=%s", charID, msg), http.StatusSeeOther)
}

// writeBan 回傳 banMessages 的鍵；找不到角色時回傳空字串。
func (a *app) writeBan(ctx context.Context, charID int32, ban, withIP bool, remote string) string {
	withIP = ban && withIP
	c, err := a.owner(ctx, charID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ""
	}
	if err == nil {
		err = a.writer.setBanned(ctx, c.Account, ban, withIP)
	}
	switch {
	case errors.Is(err, errNoLastIP):
		return "noip"
	case errors.Is(err, errGMAddress):
		return "gm"
	case err != nil:
		a.logger.Error("更新帳號封鎖狀態失敗", "char", charID, "err", err)
		return "failed"
	}
	a.logger.Info("更新帳號封鎖狀態", "account", c.Account, "char", c.Name, "banned", ban, "with_ip", withIP, "remote", remote)
	switch {
	case withIP:
		return "bannedip"
	case ban:
		return "banned"
	default:
		return "unbanned"
	}
}
