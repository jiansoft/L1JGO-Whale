package webui

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const itemFlowLimit = 500

// itemFlowRow 是一筆道具流向紀錄。
type itemFlowRow struct {
	ID                   int64
	RestoredAt           *time.Time // 已從網頁補回的時間，nil = 沒有補回過
	At                   time.Time
	ObjID, ItemID        int32
	Delta                int64
	After                int32
	EnchantFrom, Enchant int16
	Reason, Other        string
	MapID, X, Y          int32
}

// itemFlow 由新到舊回傳角色的道具流向；items 不是 nil 時只列這些道具。
func (s *store) itemFlow(ctx context.Context, charID int32, items []int32, limit int) ([]itemFlowRow, error) {
	return queryAll[itemFlowRow](ctx, s, `SELECT id, restored_at, created_at, obj_id, item_id, delta, count_after, enchant_from, enchant_lvl,
			reason, other, map_id, x, y
		FROM item_flow WHERE char_id = $1 AND ($2::int[] IS NULL OR item_id = ANY($2))
		ORDER BY created_at DESC, id DESC LIMIT $3`, charID, items, limit)
}

type itemFlowView struct {
	itemFlowRow
	Name, Map string
	Known     bool // 遊戲資料裡還有這個道具
}

// Lost 是減少的數量，給補回視窗顯示。
func (v itemFlowView) Lost() int64 { return max(0, -v.Delta) }

// Change 是增減數量的顯示文字；只有強化值改變時顯示前後強化值。
func (v itemFlowView) Change() string {
	if v.Delta == 0 {
		return "+" + strconv.Itoa(int(v.EnchantFrom)) + " → +" + strconv.Itoa(int(v.Enchant))
	}
	if v.Delta > 0 {
		return "+" + formatNumber(v.Delta)
	}
	return formatNumber(v.Delta)
}

type itemFlowPage struct {
	C          character
	Q          string
	BackTarget string
	Rows       []itemFlowView
	Truncated  bool
	Limit      int
	Admin      bool // 已設定管理密碼，可以補回道具
	Message    string
	OK         bool
}

// itemIDsByName 回傳名稱包含 q 的道具編號；沒有符合時回傳空的清單而不是 nil。
func (gd *gameData) itemIDsByName(q string) []int32 {
	ids := []int32{}
	for id, it := range gd.items {
		if strings.Contains(it.Name, q) {
			ids = append(ids, id)
		}
	}
	return ids
}

func (a *app) characterItemFlow(ctx context.Context, r *http.Request) (string, view, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 32)
	if err != nil {
		return "", view{}, errNotFound
	}
	c, err := a.store.character(ctx, int32(id))
	if err != nil {
		return "", view{}, err
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	var items []int32
	if q != "" {
		items = a.data.itemIDsByName(q)
	}
	rows, err := a.store.itemFlow(ctx, c.ID, items, itemFlowLimit)
	if err != nil {
		return "", view{}, err
	}
	page := itemFlowPage{
		C: c, Q: q, BackTarget: backTarget(safeBackURL(r.URL.Query().Get("back"))),
		Truncated: len(rows) == itemFlowLimit, Limit: itemFlowLimit, Admin: a.writer != nil,
	}
	if page.Admin {
		msg := r.URL.Query().Get("msg")
		page.Message, page.OK = restoreMessages[msg], msg == msgFlowRestored
	}
	for _, row := range rows {
		_, known := a.data.items[row.ItemID]
		page.Rows = append(page.Rows, itemFlowView{
			itemFlowRow: row, Name: a.data.item(row.ItemID).Name, Map: lookup(a.data.maps, row.MapID), Known: known,
		})
	}
	return "itemflow", view{Title: c.Name + " 道具流向", Nav: "characters", Data: page}, nil
}
