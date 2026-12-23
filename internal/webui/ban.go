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
)

var banMessages = map[string]string{
	"banned":   "已封鎖帳號。如果正在線上，幾秒內會被斷線。",
	"unbanned": "已解除封鎖，可以重新登入。",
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
	return &banForm{Message: banMessages[msg], OK: msg == "banned" || msg == "unbanned"}
}

func (w *pgWriter) setBanned(ctx context.Context, account string, banned bool) error {
	_, err := w.pool.Exec(ctx, `UPDATE accounts SET banned = $2 WHERE name = $1`, account, banned)
	return err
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
	} else if msg = a.writeBan(ctx, charID, r.PostForm.Get("ban") == "1", r.RemoteAddr); msg == "" {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/characters/%d?kmsg=%s", charID, msg), http.StatusSeeOther)
}

// writeBan 回傳 banMessages 的鍵；找不到角色時回傳空字串。
func (a *app) writeBan(ctx context.Context, charID int32, ban bool, remote string) string {
	c, err := a.owner(ctx, charID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ""
	}
	if err == nil {
		err = a.writer.setBanned(ctx, c.Account, ban)
	}
	if err != nil {
		a.logger.Error("更新帳號封鎖狀態失敗", "char", charID, "err", err)
		return "failed"
	}
	a.logger.Info("更新帳號封鎖狀態", "account", c.Account, "char", c.Name, "banned", ban, "remote", remote)
	if ban {
		return "banned"
	}
	return "unbanned"
}
