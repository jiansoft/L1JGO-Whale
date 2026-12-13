package webui

// 編輯角色的 Buff。與其他管理功能共用密碼與寫入連線池。
//
// 角色離線時 Buff 存在 character_buffs，下次進入遊戲由 loadAndRestoreBuffs 套用。
// 加成數值向遊戲的 Lua 定義查詢，這裡不另外寫一份。
// 目錄只列重新登入後效果仍在的 Buff；龍之眼之類只加抗性、而抗性不入庫的不列。

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/l1jgo/server/internal/scripting"
)

const (
	advanceSpiritID = 79
	defaultMinutes  = 30
	// 30 天。圖示封包用 uint16 秒數，超過約 1092 分鐘時遊戲內倒數不準，效果時間不受影響
	maxMinutes = 43200
)

var buffCatalog = []struct {
	Name string
	IDs  []int32
}{
	{"藥水與加速", []int32{1001, 1000, 1016, 1004, 1002}},
	{"法師", []int32{43, 54, 52, 3, 21, 8, 12, 48, 26, 42, 79, 55, 32, 63, 31, 68}},
	{"妖精", []int32{129, 137, 138, 151, 168, 148, 163, 149, 156, 166, 150, 155, 158, 160, 134, 171, 175}},
	{"黑暗妖精", []int32{101, 99, 106, 107, 102, 105}},
	{"騎士與王族", []int32{89, 90, 91, 88, 109, 110, 111, 113, 114, 115, 117}},
	{"龍騎士與幻術師", []int32{181, 185, 195, 186, 201, 204, 209, 214, 219, 216, 206, 211}},
	{"龍副本祝福", []int32{4009, 4010, 4018}},
}

// statusBuffs 是藥水類狀態：定義寫在 Go（internal/system/item_use.go），Lua 沒有。
var statusBuffs = map[int32]scripting.BuffEffect{
	1000: {BraveSpeed: 1},
	1001: {MoveSpeed: 1},
	1002: {}, // 藍色藥水：回魔加速只看有沒有這個狀態
	1004: {SP: 2},
	1016: {BraveSpeed: 3},
}

var buffMessages = map[string]string{
	"ok":       "Buff 已儲存，下次進入遊戲生效。",
	"nochange": "沒有任何變更。",
	"password": "管理密碼錯誤。",
	"online":   "這個帳號正在線上，請先登出遊戲再修改。",
	"minutes":  "持續時間要在 1 到 43200 分鐘（30 天）之間。",
	"input":    "欄位內容不正確。",
	"conflict": "勾選的新 Buff 之間互相排斥（例如兩種加速只能擇一）。",
	"failed":   "寫入失敗，詳見伺服器日誌。",
}

type buffInsert struct {
	SkillID int32
	Effect  scripting.BuffEffect
}

// buffChange 是一次寫入要做的事。
type buffChange struct {
	Add                  []buffInsert
	Remove               []int32
	Retime               []int32 // 保留但要重設時間
	Seconds              int
	DropHaste, DropBrave bool // 新增加速類時，清掉同類的舊狀態
}

// buffDef 查一個目錄內 Buff 的效果。
func (a *app) buffDef(id int32, c character) (scripting.BuffEffect, bool) {
	if eff, ok := statusBuffs[id]; ok {
		return eff, true
	}
	p := a.buffEffect(int(id), int(c.Level))
	if p == nil {
		return scripting.BuffEffect{}, false
	}
	eff := *p
	if id == advanceSpiritID { // 靈魂昇華：基礎 HP/MP 上限的五分之一
		eff.MaxHP, eff.MaxMP = int(c.MaxHP)/5, int(c.MaxMP)/5
	}
	return eff, true
}

func inCatalog(id int32) bool {
	return slices.ContainsFunc(buffCatalog, func(g struct {
		Name string
		IDs  []int32
	}) bool {
		return slices.Contains(g.IDs, id)
	})
}

func effectText(e scripting.BuffEffect) string {
	var out []string
	switch e.MoveSpeed {
	case 1:
		out = append(out, "移動加速")
	}
	if e.BraveSpeed > 0 {
		out = append(out, "攻擊加速")
	}
	for _, v := range []struct {
		name string
		n    int
	}{
		{"AC", e.AC}, {"力", e.Str}, {"敏", e.Dex}, {"體", e.Con}, {"精", e.Wis}, {"智", e.Intel}, {"魅", e.Cha},
		{"HP", e.MaxHP}, {"MP", e.MaxMP}, {"命中", e.HitMod}, {"傷害", e.DmgMod},
		{"弓命中", e.BowHit}, {"弓傷害", e.BowDmg}, {"SP", e.SP}, {"MR", e.MR},
		{"回血", e.HPR}, {"回魔", e.MPR}, {"閃避", e.Dodge},
		{"火抗", e.FireRes}, {"水抗", e.WaterRes}, {"風抗", e.WindRes}, {"地抗", e.EarthRes},
	} {
		if v.n != 0 {
			out = append(out, fmt.Sprintf("%s%+d", v.name, v.n))
		}
	}
	return strings.Join(out, " ")
}

type buffOption struct {
	ID                  int32
	Name, Effects, Left string
	Checked, Active     bool
}

type buffGroup struct {
	Name    string
	Options []buffOption
}

// buffForm 是角色頁上的 Buff 編輯視窗。
type buffForm struct {
	Message    string
	OK, Online bool
	Minutes    string
	Retime     bool
	Groups     []buffGroup
}

func (a *app) newBuffForm(c character, active []buffRow, q url.Values) *buffForm {
	msg := q.Get("bmsg")
	f := &buffForm{Message: buffMessages[msg], OK: msg == "ok", Online: c.Online, Minutes: strconv.Itoa(defaultMinutes)}
	left := map[int32]int32{}
	for _, b := range active {
		left[b.SkillID] = b.Remaining
	}
	// 失敗時保留剛才的勾選
	var kept map[string]bool
	if f.Message != "" && !f.OK {
		kept = map[string]bool{}
		for _, v := range strings.Split(q.Get("buffs"), ",") {
			kept[v] = true
		}
		f.Minutes = cmp.Or(q.Get("minutes"), f.Minutes)
		f.Retime = q.Get("retime") != ""
	}
	option := func(id int32, effects string) buffOption {
		sec, on := left[id]
		o := buffOption{ID: id, Name: a.data.buffName(id), Effects: effects, Active: on, Checked: on}
		if on {
			o.Left = formatSeconds(sec)
		}
		if kept != nil {
			o.Checked = kept[strconv.Itoa(int(id))]
		}
		return o
	}

	var other buffGroup
	for _, b := range active {
		if !inCatalog(b.SkillID) {
			other.Options = append(other.Options, option(b.SkillID, buffEffects(b)))
		}
	}
	if len(other.Options) > 0 {
		other.Name = "其他（目前生效，只能移除）"
		f.Groups = append(f.Groups, other)
	}
	for _, g := range buffCatalog {
		group := buffGroup{Name: g.Name}
		for _, id := range g.IDs {
			if eff, ok := a.buffDef(id, c); ok {
				group.Options = append(group.Options, option(id, effectText(eff)))
			}
		}
		f.Groups = append(f.Groups, group)
	}
	return f
}

func parseIDs(values []string) ([]int32, bool) {
	var out []int32
	for _, v := range values {
		id, err := strconv.ParseInt(v, 10, 32)
		if err != nil {
			return nil, false
		}
		out = append(out, int32(id))
	}
	return out, true
}

// planBuffs 比對勾選前後的差異；回傳的字串是 buffMessages 的鍵，空字串代表通過。
func (a *app) planBuffs(c character, form url.Values) (buffChange, string) {
	var ch buffChange
	checked, ok1 := parseIDs(form["buff"])
	old, ok2 := parseIDs(form["old_buff"])
	if !ok1 || !ok2 {
		return ch, "input"
	}
	var kept []int32
	for _, id := range old {
		if slices.Contains(checked, id) {
			kept = append(kept, id)
		} else {
			ch.Remove = append(ch.Remove, id)
		}
	}
	for _, id := range checked {
		if slices.Contains(old, id) {
			continue
		}
		eff, ok := a.buffDef(id, c)
		if !inCatalog(id) || !ok {
			return ch, "input"
		}
		ch.Add = append(ch.Add, buffInsert{SkillID: id, Effect: eff})
	}
	if form.Get("retime") != "" {
		ch.Retime = kept
	}

	if len(ch.Add)+len(ch.Retime) > 0 {
		minutes, err := strconv.Atoi(form.Get("minutes"))
		if err != nil || minutes < 1 || minutes > maxMinutes {
			return ch, "minutes"
		}
		ch.Seconds = minutes * 60
	}

	haste, brave := 0, 0
	for _, add := range ch.Add {
		for _, ex := range add.Effect.Exclusions {
			if slices.ContainsFunc(ch.Add, func(o buffInsert) bool { return o.SkillID == int32(ex) }) {
				return ch, "conflict"
			}
			// 原本就有、這次沒取消的互斥 Buff 由新的取代
			ch.Remove = append(ch.Remove, int32(ex))
		}
		if add.Effect.MoveSpeed > 0 {
			haste, ch.DropHaste = haste+1, true
		}
		if add.Effect.BraveSpeed > 0 {
			brave, ch.DropBrave = brave+1, true
		}
	}
	if haste > 1 || brave > 1 {
		return ch, "conflict"
	}
	if len(ch.Add)+len(ch.Remove)+len(ch.Retime) == 0 {
		return ch, "nochange"
	}
	return ch, ""
}

func (w *pgWriter) setBuffs(ctx context.Context, charID int32, ch buffChange) error {
	return pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		if err := lockOffline(ctx, tx, charID); err != nil {
			return err
		}
		drop := slices.Clone(ch.Remove)
		for _, add := range ch.Add {
			drop = append(drop, add.SkillID)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM character_buffs WHERE char_id = $1
			AND (skill_id = ANY($2) OR ($3 AND set_move_speed > 0) OR ($4 AND set_brave_speed > 0))`,
			charID, drop, ch.DropHaste, ch.DropBrave); err != nil {
			return err
		}
		if len(ch.Retime) > 0 {
			if _, err := tx.Exec(ctx, `UPDATE character_buffs SET remaining_time = $3 WHERE char_id = $1 AND skill_id = ANY($2)`,
				charID, ch.Retime, ch.Seconds); err != nil {
				return err
			}
		}
		for _, add := range ch.Add {
			e := add.Effect
			if _, err := tx.Exec(ctx, `INSERT INTO character_buffs (
					char_id, skill_id, remaining_time,
					delta_ac, delta_str, delta_dex, delta_con, delta_wis, delta_intel, delta_cha,
					delta_max_hp, delta_max_mp, delta_hit_mod, delta_dmg_mod, delta_sp, delta_mr, delta_hpr, delta_mpr,
					delta_bow_hit, delta_bow_dmg, delta_fire_res, delta_water_res, delta_wind_res, delta_earth_res,
					delta_dodge, set_move_speed, set_brave_speed
				) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27)`,
				charID, add.SkillID, ch.Seconds,
				e.AC, e.Str, e.Dex, e.Con, e.Wis, e.Intel, e.Cha,
				e.MaxHP, e.MaxMP, e.HitMod, e.DmgMod, e.SP, e.MR, e.HPR, e.MPR,
				e.BowHit, e.BowDmg, e.FireRes, e.WaterRes, e.WindRes, e.EarthRes,
				e.Dodge, e.MoveSpeed, e.BraveSpeed); err != nil {
				return fmt.Errorf("寫入 buff %d: %w", add.SkillID, err)
			}
		}
		return nil
	})
}

func (a *app) editBuffs(w http.ResponseWriter, r *http.Request) {
	charID, ok := a.adminRequest(w, r)
	if !ok {
		return
	}
	if a.buffEffect == nil {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var msg string
	if !a.checkAdminPassword(r.PostForm.Get("password")) {
		a.logger.Warn("修改 Buff：密碼錯誤", "remote", r.RemoteAddr)
		msg = "password"
	} else if msg = a.writeBuffs(ctx, charID, r.PostForm, r.RemoteAddr); msg == "" {
		http.NotFound(w, r)
		return
	}

	q := url.Values{"bmsg": {msg}}
	if msg != "ok" {
		q.Set("buffs", strings.Join(r.PostForm["buff"], ","))
		q.Set("minutes", r.PostForm.Get("minutes"))
		q.Set("retime", r.PostForm.Get("retime"))
	}
	http.Redirect(w, r, fmt.Sprintf("/characters/%d?%s#buffs", charID, q.Encode()), http.StatusSeeOther)
}

// writeBuffs 回傳 buffMessages 的鍵；找不到角色時回傳空字串。
func (a *app) writeBuffs(ctx context.Context, charID int32, form url.Values, remote string) string {
	c, err := a.owner(ctx, charID)
	var ch buffChange
	if err == nil {
		var msg string
		if ch, msg = a.planBuffs(c, form); msg != "" {
			return msg
		}
		err = a.writer.setBuffs(ctx, charID, ch)
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ""
	case errors.Is(err, errOnline):
		return "online"
	case err != nil:
		a.logger.Error("修改 Buff 失敗", "char", charID, "err", err)
		return "failed"
	}
	added := make([]int32, len(ch.Add))
	for i, add := range ch.Add {
		added[i] = add.SkillID
	}
	a.logger.Info("修改 Buff", "account", c.Account, "char", c.Name, "add", added, "remove", ch.Remove,
		"retime", ch.Retime, "seconds", ch.Seconds, "remote", remote)
	return "ok"
}
