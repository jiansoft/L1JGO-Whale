package webui

// 從道具流向補回遺失的道具，放進該帳號的個人倉庫。
// 同一筆紀錄只能補回一次：標記紀錄與放入倉庫在同一個交易內完成。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

var errAlreadyRestored = errors.New("already restored or not a loss")

const msgFlowRestored = "restored"

var restoreMessages = map[string]string{
	msgFlowRestored: "已放進個人倉庫。遊戲中若倉庫視窗開著，關掉再開就看得到。",
	"gone":          "這筆紀錄已經補回過，或已經不存在，沒有放入任何道具。",
	"password":      addMessages["password"],
	"input":         addMessages["input"],
	"item":          "遊戲資料裡已經沒有這個道具，無法補回。",
	"count":         "數量超過一次可以補回的上限，請改從角色頁分批新增。",
	"stack":         addMessages["stack"],
	"failed":        addMessages["failed"],
}

// lostItem 是流向紀錄裡減少的道具。
type lostItem struct {
	ItemID  int32
	Count   int64
	Enchant int16
}

// restoreRequest 把流向紀錄轉成倉庫新增請求；回傳的字串是 restoreMessages 的鍵，空字串代表通過。
// 流向只記錄種類、數量與強化值，祝福狀態與使用次數用道具的預設值。
func restoreRequest(items map[int32]itemTemplate, lost lostItem) (warehouseAdd, string) {
	t, ok := items[lost.ItemID]
	if !ok {
		return warehouseAdd{}, "item"
	}
	limit := int64(maxPerAdd)
	if stackable(t) {
		limit = maxStack
	}
	if lost.Count > limit {
		return warehouseAdd{}, "count"
	}
	return warehouseAdd{
		Type: whPersonal, ItemID: t.ItemID, Count: int32(lost.Count), Enchant: lost.Enchant,
		Bless: t.Bless, Charge: t.MaxChargeCount, Stackable: stackable(t),
	}, ""
}

// restoreFlow 標記流向紀錄並把 build 產生的道具放進倉庫；任何一步失敗都不留下變動。
func (w *pgWriter) restoreFlow(ctx context.Context, owner character, flowID int64, build func(lostItem) (warehouseAdd, error)) error {
	return pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		// 與同帳號的倉庫新增、刪除排隊
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, owner.Account); err != nil {
			return err
		}
		var lost lostItem
		err := tx.QueryRow(ctx, `UPDATE item_flow SET restored_at = NOW()
			WHERE id = $1 AND char_id = $2 AND delta < 0 AND restored_at IS NULL
			RETURNING item_id, -delta, enchant_lvl`, flowID, owner.ID).Scan(&lost.ItemID, &lost.Count, &lost.Enchant)
		if errors.Is(err, pgx.ErrNoRows) {
			return errAlreadyRestored
		}
		if err != nil {
			return err
		}
		req, err := build(lost)
		if err != nil {
			return err
		}
		req.Account, req.CharName = owner.Account, owner.Name
		return addOne(ctx, tx, req)
	})
}

// restoreItem 補回一筆流向紀錄減少的道具（需要管理密碼）。
func (a *app) restoreItem(w http.ResponseWriter, r *http.Request) {
	charID, ok := a.adminRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	msg := "input"
	flowID, err := strconv.ParseInt(r.PostForm.Get("flow"), 10, 64)
	switch {
	case !a.checkAdminPassword(r.PostForm.Get("password")):
		a.logger.Warn("補回道具：密碼錯誤", "remote", r.RemoteAddr)
		msg = "password"
	case err == nil:
		msg = a.writeRestore(ctx, charID, flowID, r.RemoteAddr)
		if msg == "" {
			http.NotFound(w, r)
			return
		}
	}
	q := url.Values{"msg": {msg}}
	if name := r.PostForm.Get("q"); name != "" {
		q.Set("q", name)
	}
	http.Redirect(w, r, fmt.Sprintf("/characters/%d/itemflow?%s", charID, q.Encode()), http.StatusSeeOther)
}

// rejected 是道具不符合補回條件，內容是 restoreMessages 的鍵。
type rejected string

func (r rejected) Error() string { return string(r) }

// writeRestore 回傳訊息代碼，找不到角色時回傳空字串。
func (a *app) writeRestore(ctx context.Context, charID int32, flowID int64, remote string) string {
	owner, err := a.owner(ctx, charID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ""
	}
	var added warehouseAdd
	if err == nil {
		err = a.writer.restoreFlow(ctx, owner, flowID, func(lost lostItem) (warehouseAdd, error) {
			req, msg := restoreRequest(a.data.items, lost)
			if msg != "" {
				return req, rejected(msg)
			}
			added = req
			return req, nil
		})
	}
	if reason, ok := errors.AsType[rejected](err); ok {
		return string(reason)
	}
	switch {
	case errors.Is(err, errAlreadyRestored):
		return "gone"
	case errors.Is(err, errStackTooBig):
		return "stack"
	case err != nil:
		a.logger.Error("補回道具失敗", "char", charID, "flow", flowID, "err", err)
		return "failed"
	}
	a.logger.Info("補回道具", "account", owner.Account, "char", owner.Name, "flow", flowID,
		"item", added.ItemID, "count", added.Count, "enchant", added.Enchant, "remote", remote)
	return msgFlowRestored
}
