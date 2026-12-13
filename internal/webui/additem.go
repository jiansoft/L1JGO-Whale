package webui

// 新增道具到倉庫。
// 只有設定了 L1JGO_WEB_ADMIN_PASSWORD 才啟用，每次送出都要輸入該密碼。
//
// 遊戲伺服器每次開倉庫都重新讀資料庫、堆疊用 count = count + n，
// 所以這裡寫入不會被線上的伺服器蓋掉；已開著倉庫視窗的玩家重開一次即可看到。

import (
	"cmp"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	whPersonal int16 = 3
	whElf      int16 = 4

	warehouseSlots    = 100           // Java MaxPersonalWarehouseItem 預設值
	maxStack          = 2_000_000_000 // Java L1Inventory.MAX_AMOUNT
	maxEnchant        = 20
	searchLimit       = 20
	badPasswordPause  = time.Second
	msgWarehouseAdded = "ok"
)

var (
	errWarehouseFull = errors.New("warehouse full")
	errStackTooBig   = errors.New("stack too big")
)

var addMessages = map[string]string{
	msgWarehouseAdded: "已放入倉庫。遊戲中若倉庫視窗開著，關掉再開就看得到。",
	"password":        "管理密碼錯誤。",
	"item":            "請從清單中選一個道具。",
	"count":           "數量不正確：可堆疊道具最多 20 億，不可堆疊一次最多 100 個。",
	"enchant":         "強化值要在 0 到 20 之間，且只有武器和防具可以強化。",
	"input":           "欄位內容不正確。",
	"full":            "倉庫放不下了（上限 100 格）。",
	"stack":           "加上原有數量會超過 20 億。",
	"failed":          "寫入失敗，詳見伺服器日誌。",
}

// warehouseAdd 是一次新增請求（已驗證）。
type warehouseAdd struct {
	Account, CharName string
	Type              int16
	ItemID            int32
	Count             int32
	Enchant, Bless    int16
	Charge            int16
	Stackable         bool
}

// adminWriter 是網頁僅有的寫入操作。
type adminWriter interface {
	add(ctx context.Context, req warehouseAdd) error
	setStats(ctx context.Context, charID int32, changes map[string]int64) error
	setBuffs(ctx context.Context, charID int32, change buffChange) error
}

// pgWriter 用獨立的可寫連線池；其他查詢仍走唯讀的 store。
type pgWriter struct{ pool *pgxpool.Pool }

func newPGWriter(ctx context.Context, dsn string) (*pgWriter, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return &pgWriter{pool: pool}, nil
}

func (w *pgWriter) add(ctx context.Context, req warehouseAdd) error {
	return pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		// 同帳號的新增排隊，避免容量檢查與堆疊互相踩到
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, req.Account); err != nil {
			return err
		}
		if req.Stackable {
			var id, count int32
			err := tx.QueryRow(ctx, `SELECT id, count FROM warehouse_items
				WHERE account_name = $1 AND wh_type = $2 AND item_id = $3 AND bless = $4
				ORDER BY id LIMIT 1 FOR UPDATE`, req.Account, req.Type, req.ItemID, req.Bless).Scan(&id, &count)
			switch {
			case err == nil:
				if int64(count)+int64(req.Count) > maxStack {
					return errStackTooBig
				}
				_, err = tx.Exec(ctx, `UPDATE warehouse_items SET count = count + $1 WHERE id = $2`, req.Count, id)
				return err
			case !errors.Is(err, pgx.ErrNoRows):
				return err
			}
		}

		rows, each := 1, req.Count
		if !req.Stackable {
			rows, each = int(req.Count), 1
		}
		var used int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM warehouse_items WHERE account_name = $1 AND wh_type = $2`,
			req.Account, req.Type).Scan(&used); err != nil {
			return err
		}
		if used+rows > warehouseSlots {
			return errWarehouseFull
		}
		for range rows {
			if _, err := tx.Exec(ctx, `INSERT INTO warehouse_items
				(account_name, char_name, wh_type, item_id, count, enchant_lvl, bless, identified, charge_count)
				VALUES ($1, $2, $3, $4, $5, $6, $7, TRUE, $8)`,
				req.Account, req.CharName, req.Type, req.ItemID, each, req.Enchant, req.Bless, req.Charge); err != nil {
				return err
			}
		}
		return nil
	})
}

// ---------- 道具查詢 ----------

type itemHit struct {
	ID        int32  `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Icon      int32  `json:"icon"` // 0 = 客戶端沒有圖示
	Stackable bool   `json:"stackable"`
	Enchant   bool   `json:"enchant"`
	rank      int
}

var categoryNames = map[string]string{"weapon": "武器", "armor": "防具", "etc": "道具"}

func stackable(t itemTemplate) bool { return t.Stackable || t.ItemID == adenaItemID }

func enchantable(t itemTemplate) bool { return t.Category == "weapon" || t.Category == "armor" }

// searchItems 依名稱片段或道具編號查詢。完全相符排最前，其次開頭相符、包含；
// 同等級時有圖示的優先，再依名稱長度與編號。
func searchItems(items map[int32]itemTemplate, q string, hasIcon func(int32) bool) []itemHit {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return []itemHit{}
	}
	id, idErr := strconv.ParseInt(q, 10, 32)
	hits := []itemHit{}
	for _, t := range items {
		name := strings.ToLower(t.Name)
		rank := -1
		switch {
		case t.Name == "":
		case idErr == nil && t.ItemID == int32(id):
			rank = 0
		case name == q:
			rank = 1
		case strings.HasPrefix(name, q):
			rank = 2
		case strings.Contains(name, q):
			rank = 3
		}
		if rank < 0 {
			continue
		}
		h := itemHit{ID: t.ItemID, Name: t.Name, Kind: categoryNames[t.Category], Stackable: stackable(t), Enchant: enchantable(t), rank: rank}
		if hasIcon(t.InvGfx) {
			h.Icon = t.InvGfx
		}
		hits = append(hits, h)
	}
	slices.SortFunc(hits, func(a, b itemHit) int {
		noIcon := func(h itemHit) int {
			if h.Icon == 0 {
				return 1
			}
			return 0
		}
		return cmp.Or(
			cmp.Compare(a.rank, b.rank),
			cmp.Compare(noIcon(a), noIcon(b)),
			cmp.Compare(len(a.Name), len(b.Name)),
			cmp.Compare(a.ID, b.ID),
		)
	})
	return hits[:min(len(hits), searchLimit)]
}

func (a *app) itemSearch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(searchItems(a.data.items, r.URL.Query().Get("q"), a.icons.has))
}

// ---------- 表單 ----------

// addItemForm 是角色頁上的新增表單；錯誤時保留使用者填過的值（不含密碼）。
type addItemForm struct {
	Message          string
	OK               bool
	ItemID, ItemName string
	Count, Enchant   string
	Bless, Type      string
}

func (a *app) newAddForm(q url.Values) *addItemForm {
	f := &addItemForm{Count: "1", Enchant: "0", Type: "3"}
	msg := q.Get("msg")
	f.Message, f.OK = addMessages[msg], msg == msgWarehouseAdded
	if f.Message == "" {
		return f
	}
	if id, err := strconv.ParseInt(q.Get("item"), 10, 32); err == nil {
		if t, ok := a.data.items[int32(id)]; ok {
			f.ItemID, f.ItemName = q.Get("item"), t.Name
		}
	}
	f.Count = cmp.Or(q.Get("count"), f.Count)
	f.Enchant = cmp.Or(q.Get("enchant"), f.Enchant)
	f.Type = cmp.Or(q.Get("wh"), f.Type)
	f.Bless = q.Get("bless")
	return f
}

// parseAdd 驗證表單內容；回傳的字串是 addMessages 的鍵，空字串代表通過。
func parseAdd(items map[int32]itemTemplate, form url.Values) (warehouseAdd, string) {
	var req warehouseAdd
	id, err := strconv.ParseInt(form.Get("item_id"), 10, 32)
	t, ok := items[int32(id)]
	if err != nil || !ok {
		return req, "item"
	}
	req.ItemID, req.Stackable = t.ItemID, stackable(t)

	count, err := strconv.ParseInt(form.Get("count"), 10, 32)
	limit := int64(warehouseSlots)
	if req.Stackable {
		limit = maxStack
	}
	if err != nil || count < 1 || count > limit {
		return req, "count"
	}
	req.Count = int32(count)

	enchant, err := strconv.Atoi(cmp.Or(form.Get("enchant"), "0"))
	if err != nil || enchant < 0 || enchant > maxEnchant || (enchant != 0 && (!enchantable(t) || req.Stackable)) {
		return req, "enchant"
	}
	req.Enchant = int16(enchant)

	switch form.Get("bless") {
	case "":
		req.Bless = t.Bless
	case "0", "1", "2":
		n, _ := strconv.Atoi(form.Get("bless"))
		req.Bless = int16(n)
	default:
		return req, "input"
	}

	switch form.Get("wh") {
	case "3":
		req.Type = whPersonal
	case "4":
		req.Type = whElf
	default:
		return req, "input"
	}
	req.Charge = t.MaxChargeCount
	return req, ""
}

func (a *app) checkAdminPassword(given string) bool {
	if subtle.ConstantTimeCompare([]byte(given), []byte(a.cfg.AdminPassword)) == 1 {
		return true
	}
	// 一次只處理一個錯誤嘗試，拖慢暴力猜密碼
	a.badPassword.Lock()
	defer a.badPassword.Unlock()
	time.Sleep(badPasswordPause)
	return false
}

// adminRequest 是寫入請求的共同前置檢查：功能已啟用、角色編號與表單可解析。
func (a *app) adminRequest(w http.ResponseWriter, r *http.Request) (int32, bool) {
	if a.writer == nil {
		http.NotFound(w, r)
		return 0, false
	}
	charID, err := strconv.ParseInt(r.PathValue("id"), 10, 32)
	if err != nil {
		http.NotFound(w, r)
		return 0, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "表單格式錯誤", http.StatusBadRequest)
		return 0, false
	}
	return int32(charID), true
}

func (a *app) addToWarehouse(w http.ResponseWriter, r *http.Request) {
	charID, ok := a.adminRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	req, msg := parseAdd(a.data.items, r.PostForm)
	switch {
	case !a.checkAdminPassword(r.PostForm.Get("password")):
		a.logger.Warn("新增倉庫道具：密碼錯誤", "remote", r.RemoteAddr)
		msg = "password"
	case msg == "":
		msg = a.writeAdd(ctx, charID, req, r.RemoteAddr)
		if msg == "" {
			http.NotFound(w, r)
			return
		}
	}

	q := url.Values{"msg": {msg}}
	if msg != msgWarehouseAdded {
		for _, k := range []string{"count", "enchant", "bless", "wh"} {
			q.Set(k, r.PostForm.Get(k))
		}
		q.Set("item", r.PostForm.Get("item_id"))
	}
	http.Redirect(w, r, fmt.Sprintf("/characters/%d?%s#warehouse", charID, q.Encode()), http.StatusSeeOther)
}

// writeAdd 查出角色所屬帳號後寫入；回傳訊息代碼，找不到角色時回傳空字串。
func (a *app) writeAdd(ctx context.Context, charID int32, req warehouseAdd, remote string) string {
	owner, err := a.owner(ctx, charID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ""
	}
	if err == nil {
		req.Account, req.CharName = owner.Account, owner.Name
		err = a.writer.add(ctx, req)
	}
	switch {
	case errors.Is(err, errWarehouseFull):
		return "full"
	case errors.Is(err, errStackTooBig):
		return "stack"
	case err != nil:
		a.logger.Error("新增倉庫道具失敗", "char", charID, "item", req.ItemID, "err", err)
		return "failed"
	}
	a.logger.Info("新增倉庫道具", "account", req.Account, "char", req.CharName, "wh_type", req.Type,
		"item", req.ItemID, "count", req.Count, "enchant", req.Enchant, "bless", req.Bless, "remote", remote)
	return msgWarehouseAdded
}
