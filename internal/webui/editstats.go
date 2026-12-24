package webui

// 修改角色能力值。與新增道具共用管理密碼與寫入連線池。
//
// 遊戲伺服器在角色上線期間以記憶體為準，登出與自動存檔都會蓋掉資料庫，
// 所以帳號在線時一律拒絕。資料庫只存基礎值（裝備、buff 加成在存檔時扣除），
// 這裡改的也是基礎值。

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

var errOnline = errors.New("account online")

const maxVital = 9_999_999 // 對齊 migration 027 與 4 bytes 的 HP/MP 封包

var statMessages = map[string]string{
	"ok":       "已儲存，下次進入遊戲生效。",
	"nochange": "沒有任何欄位被修改。",
	"password": "管理密碼錯誤。",
	"online":   "這個帳號正在線上，請先登出遊戲再修改。",
	"range":    "有欄位不是整數或超出允許範圍。",
	"failed":   "寫入失敗，詳見伺服器日誌。",
}

type statSpec struct {
	Key, Label string
	Min, Max   int64
	current    func(character) int64
}

// statSpecs 是表單上可修改的欄位；Key 同時是表單欄位名與資料庫欄位名。
var statSpecs = []statSpec{
	{"level", "等級", 1, 99, func(c character) int64 { return int64(c.Level) }},
	{"str", "力量", 1, 127, func(c character) int64 { return int64(c.Str) }},
	{"dex", "敏捷", 1, 127, func(c character) int64 { return int64(c.Dex) }},
	{"con", "體質", 1, 127, func(c character) int64 { return int64(c.Con) }},
	{"wis", "精神", 1, 127, func(c character) int64 { return int64(c.Wis) }},
	{"intel", "智力", 1, 127, func(c character) int64 { return int64(c.Intel) }},
	{"cha", "魅力", 1, 127, func(c character) int64 { return int64(c.Cha) }},
	{"max_hp", "HP 上限", 1, maxVital, func(c character) int64 { return int64(c.MaxHP) }},
	{"max_mp", "MP 上限", 0, maxVital, func(c character) int64 { return int64(c.MaxMP) }},
	{"lawful", "正義值", -32768, 32767, func(c character) int64 { return int64(c.Lawful) }},
	{"pk_count", "PK 次數", 0, 32767, func(c character) int64 { return int64(c.PKCount) }},
	{"food", "飽食度", 0, 225, func(c character) int64 { return int64(c.Food) }},
}

type statField struct {
	statSpec
	Value, Old string
}

// statForm 是角色頁上的修改表單。
type statForm struct {
	Message   string
	OK        bool
	Online    bool
	CanRecalc bool
	Fields    []statField
}

func (a *app) newStatForm(c character, q url.Values) *statForm {
	msg := q.Get("smsg")
	f := &statForm{Message: statMessages[msg], OK: msg == "ok", Online: c.Online, CanRecalc: a.levelUp != nil}
	for _, s := range statSpecs {
		old := strconv.FormatInt(s.current(c), 10)
		field := statField{statSpec: s, Value: old, Old: old}
		// 失敗時保留剛才改的值
		if v := q.Get(s.Key); f.Message != "" && !f.OK && v != "" {
			field.Value = v
		}
		f.Fields = append(f.Fields, field)
	}
	return f
}

// parseStats 只取使用者改過的欄位（與表單載入時的 old_ 值不同），
// 避免舊頁面把遊戲中已經變動的其他數值蓋回去。
func parseStats(form url.Values) (map[string]int64, bool) {
	changes := map[string]int64{}
	for _, s := range statSpecs {
		v := form.Get(s.Key)
		if v == "" || v == form.Get("old_"+s.Key) {
			continue
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < s.Min || n > s.Max {
			return nil, false
		}
		changes[s.Key] = n
	}
	return changes, true
}

// deriveStats 補上連動欄位：改等級要同步經驗值（遊戲由經驗反查等級），
// 並照實際升降級逐級增減 HP/MP 上限；上限變動多少，目前值就跟著變動多少。
func (a *app) deriveStats(c character, changes map[string]int64, adjust bool) {
	if level, ok := changes["level"]; ok {
		changes["exp"] = a.data.exp[int(level)]
		if adjust && a.levelUp != nil {
			pick := func(key string, old int16) int16 {
				if v, ok := changes[key]; ok {
					return int16(v)
				}
				return old
			}
			con, wis := pick("con", c.Con), pick("wis", c.Wis)
			from, to, sign := int64(c.Level), level, int64(1)
			if from > to {
				from, to, sign = to, from, -1
			}
			hp, mp := int64(c.MaxHP), int64(c.MaxMP)
			for range to - from {
				var baseHP, baseMP int64 // 降級照擲出的量扣，不看上限
				if sign > 0 {
					baseHP, baseMP = hp, mp
				}
				h, m := a.levelUp(c.ClassType, con, wis, baseHP, baseMP)
				hp += sign * int64(h)
				mp += sign * int64(m)
			}
			// 手動填的上限優先
			if _, ok := changes["max_hp"]; !ok {
				changes["max_hp"] = min(max(hp, 1), maxVital)
			}
			if _, ok := changes["max_mp"]; !ok {
				changes["max_mp"] = min(max(mp, 0), maxVital)
			}
		}
	}
	// 目前值可能含裝備加成而高於基礎上限，所以平移而不是截到上限
	if v, ok := changes["max_hp"]; ok && c.HP > 0 {
		changes["hp"] = min(max(int64(c.HP)+v-int64(c.MaxHP), 1), maxVital)
	}
	if v, ok := changes["max_mp"]; ok {
		changes["mp"] = min(max(int64(c.MP)+v-int64(c.MaxMP), 0), maxVital)
	}
}

// lockOffline 鎖住角色所屬帳號列並確認離線；寫入完成前登入流程無法把它標成在線。
func lockOffline(ctx context.Context, tx pgx.Tx, charID int32) error {
	var online bool
	if err := tx.QueryRow(ctx, `SELECT a.online FROM accounts a JOIN characters c ON c.account_name = a.name
		WHERE c.id = $1 AND c.deleted_at IS NULL FOR UPDATE OF a`, charID).Scan(&online); err != nil {
		return err
	}
	if online {
		return errOnline
	}
	return nil
}

func (w *pgWriter) setStats(ctx context.Context, charID int32, changes map[string]int64) error {
	arg := func(key string) any {
		if v, ok := changes[key]; ok {
			return v
		}
		return nil
	}
	return pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		if err := lockOffline(ctx, tx, charID); err != nil {
			return err
		}
		// high_level 跟著新等級走，避免管理員降級觸發 LevelDownRange
		_, err := tx.Exec(ctx, `UPDATE characters SET
			level = COALESCE($2, level), high_level = COALESCE($2, high_level), exp = COALESCE($3, exp),
			str = COALESCE($4, str), dex = COALESCE($5, dex), con = COALESCE($6, con),
			wis = COALESCE($7, wis), intel = COALESCE($8, intel), cha = COALESCE($9, cha),
			max_hp = COALESCE($10, max_hp), max_mp = COALESCE($11, max_mp),
			hp = COALESCE($12, hp), mp = COALESCE($13, mp),
			lawful = COALESCE($14, lawful), pk_count = COALESCE($15, pk_count), food = COALESCE($16, food)
			WHERE id = $1`, charID, arg("level"), arg("exp"),
			arg("str"), arg("dex"), arg("con"), arg("wis"), arg("intel"), arg("cha"),
			arg("max_hp"), arg("max_mp"), arg("hp"), arg("mp"),
			arg("lawful"), arg("pk_count"), arg("food"))
		return err
	})
}

func (a *app) editStats(w http.ResponseWriter, r *http.Request) {
	charID, ok := a.adminRequest(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var msg string
	if !a.checkAdminPassword(r.PostForm.Get("password")) {
		a.logger.Warn("修改角色：密碼錯誤", "remote", r.RemoteAddr)
		msg = "password"
	} else if msg = a.writeStats(ctx, charID, r.PostForm, r.RemoteAddr); msg == "" {
		http.NotFound(w, r)
		return
	}

	q := url.Values{"smsg": {msg}}
	if msg != "ok" {
		for _, s := range statSpecs {
			if v := r.PostForm.Get(s.Key); v != r.PostForm.Get("old_"+s.Key) {
				q.Set(s.Key, v)
			}
		}
	}
	http.Redirect(w, r, fmt.Sprintf("/characters/%d?%s", charID, q.Encode()), http.StatusSeeOther)
}

// writeStats 回傳 statMessages 的鍵；找不到角色時回傳空字串。
func (a *app) writeStats(ctx context.Context, charID int32, form url.Values, remote string) string {
	changes, ok := parseStats(form)
	if !ok {
		return "range"
	}
	if len(changes) == 0 {
		return "nochange"
	}
	c, err := a.owner(ctx, charID)
	if err == nil {
		a.deriveStats(c, changes, form.Get("recalc") != "")
		err = a.writer.setStats(ctx, charID, changes)
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ""
	case errors.Is(err, errOnline):
		return "online"
	case err != nil:
		a.logger.Error("修改角色失敗", "char", charID, "err", err)
		return "failed"
	}
	a.logger.Info("修改角色", "account", c.Account, "char", c.Name, "changes", changes, "remote", remote)
	return "ok"
}
