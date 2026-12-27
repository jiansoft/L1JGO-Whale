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
	"net/netip"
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

	maxPerAdd         = 100           // 不可堆疊道具一次最多新增的件數
	maxBatch          = 50            // 一次最多放入的道具種類（清單筆數）
	maxRemove         = 500           // 一次最多刪除的倉庫列數
	maxStack          = 2_000_000_000 // Java L1Inventory.MAX_AMOUNT
	maxEnchant        = 20
	searchLimit       = 20
	badPasswordPause  = time.Second
	msgWarehouseAdded = "ok"
	msgWarehouseGone  = "removed"
	msgBagGone        = "bagremoved"
)

var (
	errStackTooBig = errors.New("stack too big")
)

var addMessages = map[string]string{
	msgWarehouseAdded: "已放入倉庫。遊戲中若倉庫視窗開著，關掉再開就看得到。",
	"password":        "管理密碼錯誤。",
	"item":            "請從清單中選一個道具。",
	"count":           "數量不正確：可堆疊道具最多 20 億，不可堆疊一次最多 100 個。",
	"enchant":         "強化值要在 0 到 20 之間，且只有武器和防具可以強化。",
	"input":           "欄位內容不正確。",
	"stack":           "加上原有數量會超過 20 億。",
	"failed":          "寫入失敗，詳見伺服器日誌。",
	"batch":           "一次最多放入 50 項，請分批送出。",
	msgWarehouseGone:  "已刪除所選的倉庫道具。遊戲中若倉庫視窗開著，關掉再開就會更新。",
	msgBagGone:        "已刪除所選的背包道具。角色重新登入後生效。",
	"online":          "角色的帳號目前在線，登出遊戲後重新整理才能刪除背包道具。",
	"bagmissing":      "所選的道具已不在背包（或正裝備中），沒有刪除任何東西，請重新整理。",
	"nothing":         "請先勾選要刪除的道具。",
	"missing":         "所選的道具已不在倉庫（可能剛被玩家取走），沒有刪除任何東西，請重新整理。",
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
	add(ctx context.Context, reqs []warehouseAdd) error
	remove(ctx context.Context, account string, ids []int32) (int64, error)
	removeBag(ctx context.Context, charID int32, ids []int32) (int64, error)
	restoreFlow(ctx context.Context, owner character, flowID int64, build func(lostItem) (warehouseAdd, error)) error
	setStats(ctx context.Context, charID int32, changes map[string]int64) error
	setBanned(ctx context.Context, account string, banned, withIP bool) error
	ipBans(ctx context.Context) ([]ipBan, error)
	banIP(ctx context.Context, ip netip.Prefix, reason string) error
	unbanIP(ctx context.Context, ip netip.Prefix) (bool, error)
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

// add 把一批道具放進同一個帳號的倉庫；整批在同一個交易內，任何一項失敗就全部不寫入。
func (w *pgWriter) add(ctx context.Context, reqs []warehouseAdd) error {
	if len(reqs) == 0 {
		return nil
	}
	return pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		// 同帳號的新增、刪除排隊，避免堆疊互相踩到
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, reqs[0].Account); err != nil {
			return err
		}
		for _, req := range reqs {
			if err := addOne(ctx, tx, req); err != nil {
				return err
			}
		}
		return nil
	})
}

func addOne(ctx context.Context, tx pgx.Tx, req warehouseAdd) error {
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
	for range rows {
		if _, err := tx.Exec(ctx, `INSERT INTO warehouse_items
			(account_name, char_name, wh_type, item_id, count, enchant_lvl, bless, identified, charge_count)
			VALUES ($1, $2, $3, $4, $5, $6, $7, TRUE, $8)`,
			req.Account, req.CharName, req.Type, req.ItemID, each, req.Enchant, req.Bless, req.Charge); err != nil {
			return err
		}
	}
	return nil
}

// remove 刪除該帳號個人／精靈倉庫內指定的列（整列，含整疊數量），回傳實際刪掉幾列。
// 帳號與倉庫種類寫在條件裡，送來別人帳號或血盟倉庫的編號也刪不到。
func (w *pgWriter) remove(ctx context.Context, account string, ids []int32) (int64, error) {
	var n int64
	err := pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, account); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM warehouse_items
			WHERE account_name = $1 AND wh_type IN (3, 4) AND id = ANY($2)`, account, ids)
		n = tag.RowsAffected()
		return err
	})
	return n, err
}

// removeBag 刪除角色背包（未裝備）內指定的列，回傳實際刪掉幾列。
// 角色所屬帳號必須離線（鎖住帳號列後才檢查），否則遊戲內的背包與這裡的刪除會互相蓋掉。
// 寵物項圈被刪時一併刪掉對應的寵物資料，避免留下沒有項圈的孤兒寵物。
func (w *pgWriter) removeBag(ctx context.Context, charID int32, ids []int32) (int64, error) {
	var n int64
	err := pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		if err := lockOffline(ctx, tx, charID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT item_flow_open((NOW() AT TIME ZONE 'UTC')::date)`); err != nil { // 遊戲伺服器沒開時，今天的可能還沒準備好
			return err
		}
		// 同一句 SQL 刪除並寫入道具流向紀錄，查詢時才知道道具是從網頁刪掉的
		rows, err := tx.Query(ctx, `WITH gone AS (
				DELETE FROM character_items WHERE char_id = $1 AND NOT equipped AND id = ANY($2)
				RETURNING obj_id, item_id, count, enchant_lvl
			), logged AS (
				INSERT INTO item_flow (created_at, char_id, char_name, obj_id, item_id, item_name,
					delta, count_after, enchant_from, enchant_lvl, reason)
				SELECT NOW(), c.id, c.name, g.obj_id, g.item_id, '', -g.count::bigint, 0, g.enchant_lvl, g.enchant_lvl, '管理網頁刪除'
				FROM gone g JOIN characters c ON c.id = $1
			)
			SELECT obj_id FROM gone`, charID, ids)
		if err != nil {
			return err
		}
		objIDs, err := pgx.CollectRows(rows, pgx.RowTo[int32])
		if err != nil {
			return err
		}
		n = int64(len(objIDs))
		_, err = tx.Exec(ctx, `DELETE FROM character_pets WHERE item_obj_id = ANY($1) AND item_obj_id <> 0`, objIDs)
		return err
	})
	return n, err
}

// ---------- 道具查詢 ----------

type itemHit struct {
	ID        int32  `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Icon      int32  `json:"icon"` // 0 = 客戶端沒有圖示
	Stackable bool   `json:"stackable"`
	Enchant   bool   `json:"enchant"`
	Bless     string `json:"bless,omitempty"` // 道具本身的祝福狀態（一般為空）；同名的一般、祝福、詛咒版本靠這個分辨
	rank      int
}

var blessLabels = map[int16]string{0: "祝福", 2: "詛咒"}

var categoryNames = map[string]string{"weapon": "武器", "armor": "防具", "etc": "道具"}

func stackable(t itemTemplate) bool { return t.Stackable || t.ItemID == adenaItemID }

func enchantable(t itemTemplate) bool { return t.Category == "weapon" || t.Category == "armor" }

// searchItems（取前 searchLimit 筆，給新增道具的提示清單）依名稱片段或道具編號查詢。完全相符排最前，其次開頭相符、包含；
// 同等級時有圖示的優先，再依名稱長度與編號。
func searchItems(items map[int32]itemTemplate, q, group string, hasIcon func(int32) bool) []itemHit {
	hits := rankItems(items, q, group, hasIcon)
	return hits[:min(len(hits), searchLimit)]
}

// rankItems 回傳所有符合的道具（依相關度排序），不截斷；供圖鑑列表分頁使用。
func rankItems(items map[int32]itemTemplate, q, group string, hasIcon func(int32) bool) []itemHit {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" && group == "" {
		return []itemHit{}
	}
	id, idErr := strconv.ParseInt(q, 10, 32)
	hits := []itemHit{}
	for _, t := range items {
		name := strings.ToLower(t.Name)
		if group != "" && groupOf(t) != group {
			continue
		}
		rank := -1
		switch {
		case t.Name == "":
		case q == "":
			rank = 4 // 只選了分類、沒有輸入關鍵字：列出該分類的道具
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
		h := itemHit{ID: t.ItemID, Name: t.Name, Kind: categoryNames[t.Category], Stackable: stackable(t), Enchant: enchantable(t), rank: rank, Bless: blessLabels[t.Bless]}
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
	return hits
}

func (a *app) itemSearch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(searchItems(a.data.items, r.URL.Query().Get("q"), r.URL.Query().Get("group"), a.icons.has))
}

// ---------- 表單 ----------

// addItemForm 是角色頁上的新增表單；錯誤時保留使用者填過的值（不含密碼）。
type addItemForm struct {
	Message          string
	OK               bool
	ItemID, ItemName string
	Count, Enchant   string
	Bless, Type      string
	Groups           []itemGroup // 新增視窗的分類選單
	Removing         bool        // 訊息來自「刪除所選」；錯誤顯示在倉庫區塊，不重新打開新增視窗
	Bag              bool        // 訊息來自背包的刪除（顯示在背包區塊）
}

func (a *app) newAddForm(q url.Values) *addItemForm {
	f := &addItemForm{Count: "1", Enchant: "0", Type: "3", Groups: itemGroups}
	msg := q.Get("msg")
	f.Message, f.OK = addMessages[msg], msg == msgWarehouseAdded || msg == msgWarehouseGone || msg == msgBagGone
	if f.Message == "" {
		return f
	}
	if act := q.Get("act"); act == "del" || act == "bagdel" {
		f.Removing, f.Bag = true, act == "bagdel"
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
	limit := int64(maxPerAdd)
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
	req.Charge = t.fullCharge()
	return req, ""
}

// parseAddBatch 驗證一批新增。每一項是同一個欄位名稱的第 i 個值（item_id、count、enchant、bless 各自重複），
// 倉庫種類與密碼整批共用。只有單一項目時 enchant、bless 可以省略，與舊的單筆表單相容。
func parseAddBatch(items map[int32]itemTemplate, form url.Values) ([]warehouseAdd, string) {
	n := len(form["item_id"])
	switch {
	case n == 0:
		return nil, "item"
	case n > maxBatch:
		return nil, "batch"
	}
	column := func(name string) ([]string, bool) {
		v := form[name]
		if len(v) == 0 {
			return make([]string, n), true
		}
		return v, len(v) == n
	}
	counts, ok1 := column("count")
	enchants, ok2 := column("enchant")
	blesses, ok3 := column("bless")
	if !ok1 || !ok2 || !ok3 {
		return nil, "input"
	}
	reqs := make([]warehouseAdd, 0, n)
	for i := range n {
		req, msg := parseAdd(items, url.Values{
			"item_id": {form["item_id"][i]}, "count": {counts[i]}, "enchant": {enchants[i]},
			"bless": {blesses[i]}, "wh": {form.Get("wh")},
		})
		if msg != "" {
			return nil, msg
		}
		reqs = append(reqs, req)
	}
	return reqs, ""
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

// adminForm 是寫入請求的共同前置檢查：功能已啟用、表單可解析。
func (a *app) adminForm(w http.ResponseWriter, r *http.Request) bool {
	if a.writer == nil {
		http.NotFound(w, r)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "表單格式錯誤", http.StatusBadRequest)
		return false
	}
	return true
}

// adminRequest 是針對一個角色的寫入請求：除了 adminForm 的檢查，角色編號也要能解析。
func (a *app) adminRequest(w http.ResponseWriter, r *http.Request) (int32, bool) {
	charID, err := strconv.ParseInt(r.PathValue("id"), 10, 32)
	if err != nil {
		http.NotFound(w, r)
		return 0, false
	}
	return int32(charID), a.adminForm(w, r)
}

// wantsJSON 表示請求來自頁面上的腳本（批次新增視窗），結果以 JSON 回覆，錯誤時清單才不會被洗掉。
func wantsJSON(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "application/json")
}

func (a *app) addToWarehouse(w http.ResponseWriter, r *http.Request) {
	charID, ok := a.adminRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	reqs, msg := parseAddBatch(a.data.items, r.PostForm)
	switch {
	case !a.checkAdminPassword(r.PostForm.Get("password")):
		a.logger.Warn("新增倉庫道具：密碼錯誤", "remote", r.RemoteAddr)
		msg = "password"
	case msg == "":
		msg = a.writeAdd(ctx, charID, reqs, r.RemoteAddr)
		if msg == "" {
			http.NotFound(w, r)
			return
		}
	}

	if wantsJSON(r) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": msg == msgWarehouseAdded, "message": addMessages[msg],
			"redirect": fmt.Sprintf("/characters/%d?msg=%s#warehouse", charID, msgWarehouseAdded),
		})
		return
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
func (a *app) writeAdd(ctx context.Context, charID int32, reqs []warehouseAdd, remote string) string {
	owner, err := a.owner(ctx, charID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ""
	}
	if err == nil {
		for i := range reqs {
			reqs[i].Account, reqs[i].CharName = owner.Account, owner.Name
		}
		err = a.writer.add(ctx, reqs)
	}
	switch {
	case errors.Is(err, errStackTooBig):
		return "stack"
	case err != nil:
		a.logger.Error("新增倉庫道具失敗", "char", charID, "items", len(reqs), "err", err)
		return "failed"
	}
	for _, req := range reqs {
		a.logger.Info("新增倉庫道具", "account", req.Account, "char", req.CharName, "wh_type", req.Type,
			"item", req.ItemID, "count", req.Count, "enchant", req.Enchant, "bless", req.Bless, "remote", remote)
	}
	return msgWarehouseAdded
}

// parseRemoveIDs 取出勾選的倉庫列編號（去重）；回傳 addMessages 的鍵，空字串代表通過。
func parseRemoveIDs(form url.Values) ([]int32, string) {
	var ids []int32
	seen := map[int32]bool{}
	for _, s := range form["row"] {
		n, err := strconv.ParseInt(s, 10, 32)
		if err != nil || n < 1 {
			return nil, "input"
		}
		if !seen[int32(n)] {
			seen[int32(n)] = true
			ids = append(ids, int32(n))
		}
	}
	switch {
	case len(ids) == 0:
		return nil, "nothing"
	case len(ids) > maxRemove:
		return nil, "batch"
	}
	return ids, ""
}

// removeFromWarehouse 刪除角色所屬帳號倉庫內勾選的列（需要管理密碼）。
func (a *app) removeFromWarehouse(w http.ResponseWriter, r *http.Request) {
	charID, ok := a.adminRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ids, msg := parseRemoveIDs(r.PostForm)
	switch {
	case !a.checkAdminPassword(r.PostForm.Get("password")):
		a.logger.Warn("刪除倉庫道具：密碼錯誤", "remote", r.RemoteAddr)
		msg = "password"
	case msg == "":
		msg = a.writeRemove(ctx, charID, ids, r.RemoteAddr)
		if msg == "" {
			http.NotFound(w, r)
			return
		}
	}
	q := url.Values{"msg": {msg}, "act": {"del"}}
	http.Redirect(w, r, fmt.Sprintf("/characters/%d?%s#warehouse", charID, q.Encode()), http.StatusSeeOther)
}

// writeRemove 回傳訊息代碼，找不到角色時回傳空字串。
// 一列都沒刪到代表勾選的道具已經不在（例如剛被玩家取走）。
func (a *app) writeRemove(ctx context.Context, charID int32, ids []int32, remote string) string {
	owner, err := a.owner(ctx, charID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ""
	}
	var n int64
	if err == nil {
		n, err = a.writer.remove(ctx, owner.Account, ids)
	}
	switch {
	case err != nil:
		a.logger.Error("刪除倉庫道具失敗", "char", charID, "rows", len(ids), "err", err)
		return "failed"
	case n == 0:
		return "missing"
	}
	a.logger.Info("刪除倉庫道具", "account", owner.Account, "char", owner.Name,
		"selected", len(ids), "deleted", n, "remote", remote)
	return msgWarehouseGone
}

// removeFromBag 刪除角色背包內勾選的道具（需要管理密碼，且角色必須離線）。
func (a *app) removeFromBag(w http.ResponseWriter, r *http.Request) {
	charID, ok := a.adminRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ids, msg := parseRemoveIDs(r.PostForm)
	switch {
	case !a.checkAdminPassword(r.PostForm.Get("password")):
		a.logger.Warn("刪除背包道具：密碼錯誤", "remote", r.RemoteAddr)
		msg = "password"
	case msg == "":
		msg = a.writeRemoveBag(ctx, charID, ids, r.RemoteAddr)
		if msg == "" {
			http.NotFound(w, r)
			return
		}
	}
	q := url.Values{"msg": {msg}, "act": {"bagdel"}}
	http.Redirect(w, r, fmt.Sprintf("/characters/%d?%s#bag", charID, q.Encode()), http.StatusSeeOther)
}

// writeRemoveBag 回傳訊息代碼，找不到角色時回傳空字串。
func (a *app) writeRemoveBag(ctx context.Context, charID int32, ids []int32, remote string) string {
	owner, err := a.owner(ctx, charID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ""
	}
	var n int64
	if err == nil {
		n, err = a.writer.removeBag(ctx, charID, ids)
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ""
	case errors.Is(err, errOnline):
		return "online"
	case err != nil:
		a.logger.Error("刪除背包道具失敗", "char", charID, "rows", len(ids), "err", err)
		return "failed"
	case n == 0:
		return "bagmissing"
	}
	a.logger.Info("刪除背包道具", "account", owner.Account, "char", owner.Name,
		"selected", len(ids), "deleted", n, "remote", remote)
	return msgBagGone
}
