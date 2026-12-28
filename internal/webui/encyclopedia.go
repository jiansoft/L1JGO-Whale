package webui

// 道具與怪物圖鑑頁面：資料全部來自 gameData，不碰資料庫。

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/l1jgo/server/internal/data"
)

const pageSize = 50
const pagerWindow = 10

type pageItem struct {
	Num    int
	Href   string
	Active bool
}

// pager 是列表頁的分頁；First／Prev／Next／Last 是已經帶好查詢條件的網址，空字串代表沒有。
type pager struct {
	Page, Pages             int
	First, Prev, Next, Last string
	Items                   []pageItem
}

func newPager(path string, q url.Values, page, total int) pager {
	return newPagerSized(path, q, page, total, pageSize)
}

func newPagerSized(path string, q url.Values, page, total, size int) pager {
	pages := max((total+size-1)/size, 1)
	page = min(max(page, 1), pages)
	link := func(p int) string {
		v := url.Values{}
		for k, vals := range q {
			if k != "page" && len(vals) > 0 && vals[0] != "" {
				v.Set(k, vals[0])
			}
		}
		if p > 1 {
			v.Set("page", strconv.Itoa(p))
		}
		if enc := v.Encode(); enc != "" {
			return path + "?" + enc
		}
		return path
	}
	start := max(1, page-pagerWindow/2+1)
	end := min(pages, start+pagerWindow-1)
	start = max(1, end-pagerWindow+1)
	items := make([]pageItem, 0, end-start+1)
	for i := start; i <= end; i++ {
		items = append(items, pageItem{Num: i, Href: link(i), Active: i == page})
	}
	pg := pager{Page: page, Pages: pages, Items: items}
	if page > 1 {
		pg.First = link(1)
		pg.Prev = link(page - 1)
	}
	if page < pages {
		pg.Next = link(page + 1)
		pg.Last = link(pages)
	}
	return pg
}

func pageSlice[T any](rows []T, page int) []T {
	pages := max((len(rows)+pageSize-1)/pageSize, 1)
	page = min(max(page, 1), pages)
	return rows[(page-1)*pageSize : min(page*pageSize, len(rows))]
}

// percent 把百萬分率轉成百分比文字（去掉多餘的 0）。
func percent(chance int) string {
	s := strconv.FormatFloat(float64(chance)/10000, 'f', 4, 64)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".") + "%"
}

func quantity(lo, hi int) string {
	switch {
	case hi <= lo:
		return strconv.Itoa(max(lo, 1))
	default:
		return fmt.Sprintf("%d ～ %d", lo, hi)
	}
}

// ---------- 道具圖鑑 ----------

type catalogItemRow struct {
	ID      int32
	Name    string
	Bless   string
	Kind    string
	Icon    int32
	Sources int // 會掉這個道具的怪物數
}

type itemListPage struct {
	Q, Group string
	Tabs     []itemTab
	Rows     []catalogItemRow
	Total    int
	Pager    pager
}

// browseItems 回傳列表頁要顯示的道具：有關鍵字就依相關度排序，只選分類就依編號排序。
func browseItems(items map[int32]itemTemplate, q, group string, hasIcon func(int32) bool) []itemHit {
	if strings.TrimSpace(q) != "" {
		return rankItems(items, q, group, hasIcon)
	}
	hits := make([]itemHit, 0, len(items))
	for _, t := range items {
		if t.Name == "" || (group != "" && groupOf(t) != group) {
			continue
		}
		h := itemHit{ID: t.ItemID, Name: t.Name, Bless: blessLabels[t.Bless]}
		if hasIcon(t.InvGfx) {
			h.Icon = t.InvGfx
		}
		hits = append(hits, h)
	}
	slices.SortFunc(hits, func(a, b itemHit) int { return int(a.ID) - int(b.ID) })
	return hits
}

// itemTab 是道具圖鑑上方的一個分類頁籤；Href 已帶上目前的搜尋關鍵字。
type itemTab struct {
	Label, Href string
	Count       int
	On          bool
}

func itemTabs(q, group string, counts map[string]int, total int) []itemTab {
	href := func(g string) string {
		v := url.Values{}
		if q != "" {
			v.Set("q", q)
		}
		if g != "" {
			v.Set("group", g)
		}
		if enc := v.Encode(); enc != "" {
			return "/items?" + enc
		}
		return "/items"
	}
	tabs := []itemTab{{"全部", href(""), total, group == ""}}
	for _, c := range groupChips(counts) {
		tabs = append(tabs, itemTab{c.Label, href(c.Key), c.Count, c.Key == group})
	}
	return tabs
}

func (a *app) itemList(_ context.Context, r *http.Request) (string, view, error) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	group := r.URL.Query().Get("group")
	if _, ok := itemGroupLabels[group]; !ok {
		group = ""
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))

	// 頁籤上的數量是目前關鍵字在各分類的筆數，所以先找全部分類再依頁籤過濾
	all := browseItems(a.data.items, q, "", a.icons.has)
	counts := map[string]int{}
	for _, h := range all {
		counts[groupOf(a.data.items[h.ID])]++
	}
	hits := all
	if group != "" {
		hits = slices.DeleteFunc(slices.Clone(all), func(h itemHit) bool { return groupOf(a.data.items[h.ID]) != group })
	}
	rows := make([]catalogItemRow, 0, min(len(hits), pageSize))
	for _, h := range pageSlice(hits, page) {
		t := a.data.items[h.ID]
		rows = append(rows, catalogItemRow{
			ID: h.ID, Name: h.Name, Bless: h.Bless, Kind: itemGroupLabels[groupOf(t)], Icon: h.Icon,
			Sources: len(a.data.cat.sources(h.ID)),
		})
	}
	return "items", view{Title: "道具圖鑑", Nav: "items", Data: itemListPage{
		Q: q, Group: group, Tabs: itemTabs(q, group, counts, len(all)), Rows: rows, Total: len(hits),
		Pager: newPager("/items", r.URL.Query(), page, len(hits)),
	}}, nil
}

func (c *catalog) sources(itemID int32) []dropSource {
	if c == nil {
		return nil
	}
	return c.droppedBy[itemID]
}

type dropRow struct {
	ID            int32 // 道具編號（怪物頁）或怪物編號（道具頁）
	Name          string
	Icon          int32
	Bless         string
	Level         int16
	Boss          bool
	Quantity      string
	Chance        string
	EnchantNotice string
}

type soldRow struct {
	NpcID  int32
	Name   string
	Price  string
	Pack   int32
	Detail string
}

type itemPage struct {
	ID          int32
	Name, Bless string
	Group       string
	Icon        int32
	Tip         *tooltip
	Desc        string
	HasDescFile bool
	Drops       []dropRow
	Sold        []soldRow
}

func (a *app) itemDetail(_ context.Context, r *http.Request) (string, view, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 32)
	if err != nil {
		return "", view{}, errNotFound
	}
	t, ok := a.data.items[int32(id)]
	if !ok {
		return "", view{}, errNotFound
	}
	p := itemPage{
		ID: t.ItemID, Name: t.Name, Bless: blessLabels[t.Bless], Group: itemGroupLabels[groupOf(t)],
		Tip: buildTooltip(t, 0, t.Bless, ""), Desc: a.data.cat.description(t.ItemDescID),
		HasDescFile: a.data.cat != nil && len(a.data.cat.itemDesc) > 0,
	}
	if a.icons.has(t.InvGfx) {
		p.Icon = t.InvGfx
	}
	for _, s := range a.data.cat.sources(t.ItemID) {
		row := dropRow{ID: s.MobID, Name: lookup(a.data.npcs, s.MobID), Quantity: quantity(s.Min, s.Max), Chance: percent(s.Chance)}
		if m := a.data.cat.monster(s.MobID); m != nil {
			row.Level, row.Boss = m.Level, m.Boss
		}
		if s.EnchantLevel > 0 {
			row.EnchantNotice = fmt.Sprintf("+%d", s.EnchantLevel)
		}
		p.Drops = append(p.Drops, row)
	}
	if a.data.cat != nil {
		for _, o := range a.data.cat.soldBy[t.ItemID] {
			p.Sold = append(p.Sold, soldRow{NpcID: o.NpcID, Name: lookup(a.data.npcs, o.NpcID), Price: formatNumber(o.Price), Pack: o.Pack})
		}
	}
	return "item", view{Title: t.Name, Nav: "items", Data: p}, nil
}

// ---------- 怪物圖鑑 ----------

type monsterRow struct {
	Gfx   int32 // 有圖片時才有值
	ID    int32
	Name  string
	Level int16
	HP    int32
	Exp   int32
	Boss  bool
	Drops int
	Maps  string
}

type monsterListPage struct {
	Q        string
	Min, Max string
	BossOnly bool
	Rows     []monsterRow
	Total    int
	Pager    pager
}

func (a *app) mapNames(spots []spawnSpot, limit int) string {
	var names []string
	for _, s := range spots {
		name := lookup(a.data.maps, s.MapID)
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if len(names) > limit {
		return strings.Join(names[:limit], "、") + fmt.Sprintf(" 等 %d 張", len(names))
	}
	return strings.Join(names, "、")
}

func (a *app) monsterList(_ context.Context, r *http.Request) (string, view, error) {
	qv := r.URL.Query()
	q := strings.TrimSpace(qv.Get("q"))
	lo, _ := strconv.Atoi(qv.Get("min"))
	hi, _ := strconv.Atoi(qv.Get("max"))
	boss := qv.Get("boss") == "1"
	page, _ := strconv.Atoi(qv.Get("page"))

	id, idErr := strconv.ParseInt(q, 10, 32)
	var rows []monsterRow
	if cat := a.data.cat; cat != nil {
		for _, m := range cat.monsters {
			lvl := int(m.Level)
			switch {
			case q != "" && !(strings.Contains(strings.ToLower(m.Name), strings.ToLower(q)) || (idErr == nil && m.NpcID == int32(id))):
				continue
			case lo > 0 && lvl < lo, hi > 0 && lvl > hi, boss && !m.Boss:
				continue
			}
			rows = append(rows, monsterRow{
				Gfx: a.monsterGfx(m), ID: m.NpcID, Name: m.Name, Level: m.Level, HP: m.HP, Exp: m.Exp, Boss: m.Boss, Drops: m.DropCount,
				Maps: a.mapNames(cat.spawns[m.NpcID], 2),
			})
		}
	}
	return "monsters", view{Title: "怪物圖鑑", Nav: "monsters", Data: monsterListPage{
		Q: q, Min: qv.Get("min"), Max: qv.Get("max"), BossOnly: boss,
		Rows: pageSlice(rows, page), Total: len(rows), Pager: newPager("/monsters", qv, page, len(rows)),
	}}, nil
}

type spawnRow struct {
	MapName string
	Area    string
	Count   int
	Respawn string
	Cycle   string
}

type monsterPage struct {
	Gfx    int32
	ID     int32
	Name   string
	Level  int16
	Boss   bool
	Stats  []tipLine
	Resist []tipLine
	Flags  []string
	Spawns []spawnRow
	Drops  []dropRow
}

var attrWeak = []struct {
	bit  int16
	name string
}{{1, "地"}, {2, "火"}, {4, "水"}, {8, "風"}}

var poisonKinds = map[byte]string{1: "傷害毒", 2: "沉默毒", 4: "麻痺毒"}

var undeadKinds = map[int16]string{
	data.UndeadNormal: "不死系", data.UndeadDemon: "惡魔系", data.UndeadBoss: "不死系",
	data.UndeadNoWeakness: "不死系（不怕銀製與祝福武器）", data.UndeadSilverOnly: "怕銀製武器",
}

// valueRange 顯示固定數值，或「最低～最高」；high 為 0 代表沒有範圍。
func valueRange(low, high int32) string {
	if high == 0 {
		return formatNumber(low)
	}
	return formatNumber(low) + "～" + formatNumber(high)
}

func regenText(amount int32, intervalMillis int) string {
	return fmt.Sprintf("每 %g 秒 %s", float64(intervalMillis)/1000, formatNumber(amount))
}

func respawnText(shortest, sec int) string {
	switch {
	case shortest > 0 && shortest < sec && shortest%60 == 0 && sec%60 == 0:
		return fmt.Sprintf("%d～%d 分鐘", shortest/60, sec/60)
	case shortest > 0 && shortest < sec:
		return fmt.Sprintf("%d～%d 秒", shortest, sec)
	case sec <= 0: // 屍體消失後就重生
		return "馬上"
	case sec%3600 == 0:
		return fmt.Sprintf("%d 小時", sec/3600)
	case sec%60 == 0:
		return fmt.Sprintf("%d 分鐘", sec/60)
	}
	return fmt.Sprintf("%d 秒", sec)
}

func (a *app) monsterDetail(_ context.Context, r *http.Request) (string, view, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 32)
	if err != nil {
		return "", view{}, errNotFound
	}
	m := a.data.cat.monster(int32(id))
	if m == nil {
		return "", view{}, errNotFound
	}
	p := monsterPage{Gfx: a.monsterGfx(m), ID: m.NpcID, Name: m.Name, Level: m.Level, Boss: m.Boss}
	line := func(label string, v any) { p.Stats = append(p.Stats, tipLine{label, fmt.Sprint(v)}) }
	line("等級", valueRange(int32(m.Level), int32(m.RandomLevel)))
	line("HP", valueRange(m.HP, m.RandomHP))
	line("MP", valueRange(m.MP, m.RandomMP))
	if m.HPR > 0 {
		line("自動回血", regenText(m.HPR, m.HPRInterval))
	}
	if m.MPR > 0 {
		line("自動回魔", regenText(m.MPR, m.MPRInterval))
	}
	line("防禦 AC", valueRange(int32(m.AC), int32(m.RandomAC)))
	line("魔防 MR", m.MR)
	if m.DamageReduction > 0 {
		line("物理傷害減免", m.DamageReduction)
	}
	if m.RandomExp {
		line("經驗值", "等級 × 等級 ＋ 1")
	} else {
		line("經驗值", formatNumber(m.Exp))
	}
	line("正義值", m.Lawful)
	line("力量／敏捷／體質", fmt.Sprintf("%d／%d／%d", m.STR, m.DEX, m.CON))
	line("精神／智力", fmt.Sprintf("%d／%d", m.WIS, m.INT))
	if m.Size != "" {
		line("體型", map[string]string{"small": "小型", "large": "大型"}[m.Size])
	}
	if m.Ranged > 1 {
		line("攻擊距離", m.Ranged)
	}
	if m.AtkSpeed > 0 {
		line("攻擊間隔", fmt.Sprintf("%d ms", m.AtkSpeed))
	}
	if m.PassiveSpeed > 0 {
		line("移動間隔", fmt.Sprintf("%d ms", m.PassiveSpeed))
	}
	if m.Family != "" {
		line("種族", m.Family)
	}
	for _, rs := range []struct {
		name string
		v    int16
	}{{"火抗", m.FireRes}, {"水抗", m.WaterRes}, {"風抗", m.WindRes}, {"地抗", m.EarthRes}} {
		if rs.v != 0 {
			p.Resist = append(p.Resist, tipLine{rs.name, fmt.Sprintf("%d", rs.v)})
		}
	}
	var weak []string
	for _, w := range attrWeak {
		if m.WeakAttr&w.bit != 0 {
			weak = append(weak, w.name)
		}
	}
	if len(weak) > 0 {
		p.Resist = append(p.Resist, tipLine{"害怕屬性", strings.Join(weak, "、")})
	}
	for _, f := range []struct {
		on   bool
		text string
	}{
		{m.Boss, "Boss"}, {m.Agro, "主動攻擊"}, {m.Undead && undeadKinds[m.UndeadType] == "", "不死系"},
		{undeadKinds[m.UndeadType] != "", undeadKinds[m.UndeadType]}, {m.Tameable, "可馴服"},
		{m.CantResurrect, "無法復活"}, {m.Hard, "堅硬"}, {m.EraseImmune, "緩速與吸魔無效"},
		{m.AgroPoly, "主動攻擊變身玩家"}, {m.AgroInvis, "看得到隱身"}, {m.Teleport, "會瞬移"},
		{m.PickupItem, "會撿走地上道具"}, {m.Doppel, "會變成目標的樣子"}, {m.BraveSpeed, "二段加速"},
	} {
		if f.on {
			p.Flags = append(p.Flags, f.text)
		}
	}
	if k := poisonKinds[m.PoisonAtk]; k != "" {
		p.Flags = append(p.Flags, "攻擊附帶"+k)
	}
	for _, class := range m.AgroGfx {
		p.Flags = append(p.Flags, "主動攻擊"+className(int16(class)))
	}
	if next := a.data.cat.monster(m.TransformID); next != nil {
		p.Flags = append(p.Flags, "被打倒後變成 "+next.Name)
	}
	for _, from := range a.data.cat.monsters {
		if from.TransformID == m.NpcID {
			p.Flags = append(p.Flags, fmt.Sprintf("由 %s（%d）變身而來", from.Name, from.NpcID))
		}
	}

	for _, s := range a.data.cat.spawns[m.NpcID] {
		row := spawnRow{MapName: lookup(a.data.maps, s.MapID), Area: s.Area, Count: s.Count, Respawn: respawnText(s.RespawnMin, s.RespawnSec), Cycle: s.Cycle}
		p.Spawns = append(p.Spawns, row)
	}
	drops := slices.Clone(a.data.cat.dropsByMob[m.NpcID])
	slices.SortStableFunc(drops, func(x, y data.DropItem) int { return y.Chance - x.Chance })
	for _, d := range drops {
		t := a.data.item(d.ItemID)
		row := dropRow{ID: d.ItemID, Name: t.Name, Bless: blessLabels[t.Bless], Quantity: quantity(d.Min, d.Max), Chance: percent(d.Chance)}
		if a.icons.has(t.InvGfx) {
			row.Icon = t.InvGfx
		}
		if d.EnchantLevel > 0 {
			row.EnchantNotice = fmt.Sprintf("+%d", d.EnchantLevel)
		}
		p.Drops = append(p.Drops, row)
	}
	return "monster", view{Title: m.Name, Nav: "monsters", Data: p}, nil
}

// monsterGfx 回傳怪物的圖形編號；沒有圖片時回傳 0。
func (a *app) monsterGfx(m *monster) int32 {
	if m.GfxID > 0 && a.monsterImgs.has(m.GfxID) {
		return m.GfxID
	}
	return 0
}
