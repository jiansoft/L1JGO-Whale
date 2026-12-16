package webui

// 魔法與技能圖鑑：依職業分頁，列出該職業可以學的魔法與技能。資料全部來自遊戲目錄，不碰資料庫。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/l1jgo/server/internal/data"
)

// skillClass 是技能圖鑑的一個職業頁籤。Levels 是該職業能學的 skill_level。
// 一般魔法（1～10 級）的職業對照來自 spellbook_level_req.yaml（移植自 Java 的魔法書使用限制），
// 職業專屬技能的等級區間與 scripts/skill/spellshop.lua 一致。
type skillClass struct {
	Key, Label string
	Type       int // 職業編號：0 王族、1 騎士、2 妖精、3 法師、4 黑暗妖精、5 龍騎士、6 幻術師
	Levels     []int
}

var skillClasses = []skillClass{
	{"royal", "王族", 0, []int{1, 2, 15}},
	{"knight", "騎士", 1, []int{1, 11, 12}},
	{"elf", "妖精", 2, []int{1, 2, 3, 4, 5, 6, 17, 18, 19, 20, 21, 22}},
	{"wizard", "法師", 3, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}},
	{"darkelf", "黑暗妖精", 4, []int{1, 2, 13, 14}},
	{"dragonknight", "龍騎士", 5, []int{23, 24, 25}},
	{"illusionist", "幻術師", 6, []int{26, 27, 28}},
}

// bookKinds 是技能書的名稱前綴，格式為「前綴(技能名)」。
var bookKinds = []string{"魔法書", "技術書", "精靈水晶", "記憶水晶", "黑暗精靈水晶", "龍騎士書板"}

var bookName = regexp.MustCompile(`^(.+?)\((.+)\)$`)

type bookReq struct {
	Min  int32         `yaml:"item_min"`
	Max  int32         `yaml:"item_max"`
	Reqs map[int]int16 `yaml:"reqs"`
}

// skillDescFile 是魔法與技能的說明文字（官方網站與攻略百科的文字，屬於遊戲內容，與道具說明一樣不進版本控制）；
// 沒有這個檔案時圖鑑只是不顯示說明。
const skillDescFile = "data/text/skilldesc.yaml"

// skillText 是一個技能的對象與效果說明。
type skillText struct {
	Name   string `yaml:"name"`
	Target string `yaml:"target"`
	Desc   string `yaml:"desc"`
}

type skillCatalog struct {
	texts  map[string]skillText // 技能名 → 說明
	skills []*data.SkillInfo    // 依等級、編號排序，不含沒有名稱的保留欄位與怪物專用技能
	byID   map[int32]*data.SkillInfo
	books  map[string]int32 // 技能名 → 技能書的道具編號（同名取最小編號）
	reqs   []bookReq
	icons  map[int32]int32 // skill_id → 圖示編號（客戶端法術圖示表沒有的技能）
}

func loadSkillCatalog(dir string, items map[int32]itemTemplate) (*skillCatalog, error) {
	table, err := data.LoadSkillTable(filepath.Join(dir, "data", "yaml", "skill_list.yaml"))
	if err != nil {
		return nil, err
	}
	var req struct {
		Reqs []bookReq `yaml:"spellbook_level_reqs"`
	}
	if err := readYAML(dir, "spellbook_level_req.yaml", &req); err != nil {
		return nil, err
	}
	c := &skillCatalog{byID: map[int32]*data.SkillInfo{}, books: map[string]int32{}, reqs: req.Reqs}
	var ov struct {
		Icons []struct {
			SkillID int32 `yaml:"skill_id"`
			Icon    int32 `yaml:"icon"`
		} `yaml:"icons"`
	}
	if err := readYAML(dir, "skill_icon_override.yaml", &ov); err != nil {
		return nil, err
	}
	c.icons = make(map[int32]int32, len(ov.Icons))
	for _, i := range ov.Icons {
		c.icons[i.SkillID] = i.Icon
	}
	c.texts, err = loadSkillTexts(filepath.Join(dir, skillDescFile))
	if err != nil {
		return nil, err
	}
	for _, s := range table.All() {
		// skill_level 0 是怪物專用技能；名稱是 none 的是保留欄位；編號超過 maxPlayerSkillID 的是怪物技能（例如 41453）
		if s.SkillLevel > 0 && s.SkillID <= maxPlayerSkillID && s.Name != "" && s.Name != "none" {
			c.skills = append(c.skills, s)
			c.byID[s.SkillID] = s
		}
	}
	slices.SortFunc(c.skills, func(a, b *data.SkillInfo) int {
		if a.SkillLevel != b.SkillLevel {
			return a.SkillLevel - b.SkillLevel
		}
		return int(a.SkillID) - int(b.SkillID)
	})
	for id, it := range items {
		m := bookName.FindStringSubmatch(it.Name)
		if m == nil || !slices.Contains(bookKinds, m[1]) {
			continue
		}
		if prev, ok := c.books[m[2]]; !ok || id < prev {
			c.books[m[2]] = id
		}
	}
	return c, nil
}

// loadSkillTexts 讀說明文字檔；檔案不存在回傳空表。
func loadSkillTexts(path string) (map[string]skillText, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]skillText{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f struct {
		Skills []skillText `yaml:"skills"`
	}
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("解析 %s: %w", path, err)
	}
	out := make(map[string]skillText, len(f.Skills))
	for _, s := range f.Skills {
		out[s.Name] = s
	}
	return out, nil
}

// learnLevel 回傳職業學習這個技能所需的角色等級（由技能書的使用限制查得）；查不到回傳 0。
func (c *skillCatalog) learnLevel(book int32, classType int) int {
	for _, r := range c.reqs {
		if book >= r.Min && book <= r.Max {
			return int(r.Reqs[classType])
		}
	}
	return 0
}

// maxPlayerSkillID 是玩家技能的最大編號（客戶端法術圖示表也只到 220 左右）。
const maxPlayerSkillID = 255

var elementNames = map[int]string{1: "地", 2: "火", 4: "水", 8: "風", 16: "光"}

// skillKind 把技能粗分成攻擊、治癒、輔助與其他。
func skillKind(s *data.SkillInfo) string {
	switch {
	case s.Target == "attack":
		return "攻擊"
	case s.Type&16 != 0:
		return "治癒"
	case s.BuffDuration > 0 || s.Target == "buff":
		return "輔助"
	}
	return "其他"
}

// skillReach 描述施放距離與影響範圍。
func skillReach(s *data.SkillInfo) string {
	var parts []string
	switch {
	case s.Ranged < 0:
		parts = append(parts, "接觸")
	case s.Ranged == 0:
		parts = append(parts, "自身")
	default:
		parts = append(parts, fmt.Sprintf("%d 格", s.Ranged))
	}
	switch {
	case s.Area < 0:
		parts = append(parts, "全畫面")
	case s.Area > 0:
		parts = append(parts, fmt.Sprintf("範圍 %d 格", s.Area))
	}
	return strings.Join(parts, "・")
}

// skillDuration 把秒數轉成「1 小時 30 分」這類文字；0 表示瞬發。
func skillDuration(sec int) string {
	if sec <= 0 {
		return ""
	}
	var parts []string
	if h := sec / 3600; h > 0 {
		parts = append(parts, fmt.Sprintf("%d 小時", h))
	}
	if m := sec % 3600 / 60; m > 0 {
		parts = append(parts, fmt.Sprintf("%d 分", m))
	}
	if s := sec % 60; s > 0 {
		parts = append(parts, fmt.Sprintf("%d 秒", s))
	}
	return strings.Join(parts, " ")
}

// skillReuse 把冷卻毫秒數轉成秒；太短（不到 0.1 秒）視為沒有冷卻。
func skillReuse(ms int) string {
	if ms < 100 {
		return ""
	}
	return strings.TrimSuffix(strconv.FormatFloat(float64(ms)/1000, 'f', 1, 64), ".0") + " 秒"
}

type skillRow struct {
	ID        int32
	Name      string
	Icon      int32
	Kind      string
	Element   string
	Cost      string // 消耗的 MP、HP
	Item      string // 消耗的道具
	ItemID    int32
	Reach     string
	Duration  string
	Reuse     string
	Chance    string
	Target    string // 作用對象
	Desc      string // 效果說明
	Learn     string // 學習需要的角色等級
	BookID    int32
	BookLabel string
}

type skillGroup struct {
	Level int
	Title string
	Rows  []skillRow
}

type skillTab struct {
	Label, Href string
	Count       int
	On          bool
}

type skillListPage struct {
	Q      string
	Class  string
	Tabs   []skillTab
	Groups []skillGroup
	Total  int
}

func (a *app) skillRow(sc *skillCatalog, s *data.SkillInfo, classType int) skillRow {
	r := skillRow{
		ID: s.SkillID, Name: s.Name, Kind: skillKind(s), Element: elementNames[s.Attr],
		Reach: skillReach(s), Duration: skillDuration(s.BuffDuration), Reuse: skillReuse(s.ReuseDelay),
	}
	if t, ok := sc.texts[s.Name]; ok {
		r.Target, r.Desc = t.Target, t.Desc
	}
	if s.ProbabilityValue > 0 {
		r.Chance = fmt.Sprintf("%d%%", s.ProbabilityValue)
	}
	var cost []string
	if s.MpConsume > 0 {
		cost = append(cost, fmt.Sprintf("MP %d", s.MpConsume))
	}
	if s.HpConsume > 0 {
		cost = append(cost, fmt.Sprintf("HP %d", s.HpConsume))
	}
	r.Cost = strings.Join(cost, "、")
	if s.ItemConsumeID > 0 {
		r.ItemID = int32(s.ItemConsumeID)
		r.Item = lookupItem(a.data.items, r.ItemID)
		if s.ItemConsumeCount > 1 {
			r.Item += fmt.Sprintf(" ×%d", s.ItemConsumeCount)
		}
	}
	// 先用客戶端法術圖示表；表上沒有的技能（168 號之後與騎士、龍騎士、幻術師等）用 skill_icon_override.yaml。
	// 不能拿技能書或同名道具的圖示頂替：那些是通用的水晶圖示，既不對、也會讓不同技能長得一樣。
	if spells := a.icons.spells(); int(s.SkillID) <= len(spells) && spells[s.SkillID-1] != 0 && a.icons.has(spells[s.SkillID-1]) {
		r.Icon = spells[s.SkillID-1]
	} else if icon := sc.icons[s.SkillID]; icon != 0 && a.icons.has(icon) {
		r.Icon = icon
	}
	if book, ok := sc.books[s.Name]; ok {
		r.BookID, r.BookLabel = book, a.data.items[book].Name
		if lv := sc.learnLevel(book, classType); lv > 0 {
			r.Learn = fmt.Sprintf("Lv.%d", lv)
		}
	}
	return r
}

func lookupItem(items map[int32]itemTemplate, id int32) string {
	if it, ok := items[id]; ok && it.Name != "" {
		return it.Name
	}
	return fmt.Sprintf("#%d", id)
}

func (a *app) skillList(_ context.Context, r *http.Request) (string, view, error) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	class := r.URL.Query().Get("class")
	cur := skillClasses[0]
	for _, c := range skillClasses {
		if c.Key == class {
			cur = c
		}
	}
	sc := a.data.skillCat
	page := skillListPage{Q: q, Class: cur.Key}
	href := func(key string) string {
		v := url.Values{"class": {key}}
		if q != "" {
			v.Set("q", q)
		}
		return "/skills?" + v.Encode()
	}
	match := func(s *data.SkillInfo) bool {
		return q == "" || strings.Contains(strings.ToLower(s.Name), strings.ToLower(q)) || strconv.Itoa(int(s.SkillID)) == q
	}
	for _, c := range skillClasses {
		count := 0
		if sc != nil {
			for _, s := range sc.skills {
				if slices.Contains(c.Levels, s.SkillLevel) && match(s) {
					count++
				}
			}
		}
		page.Tabs = append(page.Tabs, skillTab{Label: c.Label, Href: href(c.Key), Count: count, On: c.Key == cur.Key})
	}
	if sc != nil {
		for _, s := range sc.skills {
			if !slices.Contains(cur.Levels, s.SkillLevel) || !match(s) {
				continue
			}
			if n := len(page.Groups); n == 0 || page.Groups[n-1].Level != s.SkillLevel {
				page.Groups = append(page.Groups, skillGroup{Level: s.SkillLevel, Title: skillGroupTitle(cur, s.SkillLevel)})
			}
			g := &page.Groups[len(page.Groups)-1]
			g.Rows = append(g.Rows, a.skillRow(sc, s, cur.Type))
			page.Total++
		}
	}
	return "skills", view{Title: "魔法與技能圖鑑", Nav: "skills", Data: page}, nil
}

// skillGroupTitle 是分組標題：一般魔法稱「N 級魔法」，職業專屬技能稱「職業專屬技能」。
func skillGroupTitle(c skillClass, level int) string {
	if level <= 10 {
		return fmt.Sprintf("%d 級魔法", level)
	}
	i := 0
	for _, l := range c.Levels {
		if l > 10 {
			i++
		}
		if l == level {
			break
		}
	}
	return fmt.Sprintf("%s專屬技能 %d", c.Label, i)
}
