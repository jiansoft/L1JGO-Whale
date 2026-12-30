package webui

import (
	"bytes"
	"context"
	"crypto/subtle"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/l1jgo/server/internal/scripting"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed tooltip.js
var tooltipJS []byte

//go:embed admin.js
var adminJS []byte

//go:embed app.css
var appCSS []byte

//go:embed app.js
var appJS []byte

func serveAsset(contentType string, data []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(data)
	}
}

func firstRune(s string) string {
	for _, r := range s {
		return string(r)
	}
	return "?"
}

var classColors = []string{"#e2b969", "#f87171", "#4ade80", "#38bdf8", "#c084fc", "#fb923c", "#2dd4bf"}

type donutSlice struct {
	Label  string
	Count  int64
	Color  string
	Dash   string
	Offset string
}

func buildClassDonut(rows []countRow) ([]donutSlice, int64) {
	var total int64
	for _, r := range rows {
		total += r.Count
	}
	if total == 0 {
		return nil, 0
	}
	out := make([]donutSlice, 0, len(rows))
	var offset float64 = 25
	for _, r := range rows {
		pct := float64(r.Count) * 100 / float64(total)
		color := "#a1a1aa"
		if r.Key >= 0 && int(r.Key) < len(classColors) {
			color = classColors[r.Key]
		}
		out = append(out, donutSlice{
			Label:  className(int16(r.Key)),
			Count:  r.Count,
			Color:  color,
			Dash:   fmt.Sprintf("%.2f %.2f", pct, 100-pct),
			Offset: fmt.Sprintf("%.2f", offset),
		})
		offset -= pct
	}
	return out, total
}

type app struct {
	logger      *slog.Logger
	cfg         config
	serverName  string
	store       *store
	data        *gameData
	pages       map[string]*template.Template
	probe       portProbe
	icons       iconSource
	monsterImgs monsterImages // 怪物圖片（依 gfx_id）

	// writer 只在設定管理密碼時非 nil。
	writer      adminWriter
	levelUp     func(c character, con, wis int16, baseHP, baseMP int64) (hp, mp int) // 升一級的增加量，不超過職業上限；nil = 未啟用
	buffEffect  func(skillID, level int) *scripting.BuffEffect                       // nil = 未啟用管理功能
	owner       func(context.Context, int32) (character, error)
	badPassword sync.Mutex
}

// portProbe 快取遊戲埠探測結果，避免頻繁重新整理在遊戲伺服器留下大量連線紀錄。
type portProbe struct {
	mu sync.Mutex
	at time.Time
	up bool
}

func (p *portProbe) check(addr string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.at) < time.Minute {
		return p.up
	}
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	p.up, p.at = err == nil, time.Now()
	if err == nil {
		_ = conn.Close()
	}
	return p.up
}

var classNames = []string{"王族", "騎士", "精靈", "法師", "黑暗精靈", "龍騎士", "幻術師"}

var slotNames = map[int16]string{
	1: "頭盔", 2: "盔甲", 3: "手套", 4: "靴子", 5: "盾牌", 6: "斗篷", 7: "戒指 1", 8: "戒指 2",
	9: "項鍊", 10: "腰帶", 11: "武器", 12: "耳環", 13: "臂甲", 14: "內衣", 15: "戒指 3", 16: "戒指 4",
	17: "符石", 18: "符石 2", 19: "耳環 2", 20: "褲子", 21: "擴充 1", 22: "擴充 2", 23: "擴充 3",
	24: "擴充 4", 25: "徽章", 26: "盾甲",
}

var castleNames = map[int32]string{
	1: "肯特城", 2: "妖魔城", 3: "風木城", 4: "奇巖城",
	5: "海音城", 6: "侏儒城", 7: "亞丁城", 8: "狄亞得要塞",
}

var clanRankNames = map[int16]string{
	2:  "聯盟一般",
	3:  "聯盟副君主",
	4:  "聯盟君主",
	5:  "聯盟見習",
	6:  "聯盟守護騎士",
	7:  "一般成員",
	8:  "見習成員",
	9:  "守護騎士",
	10: "君主",
}

func clanRankName(rank int16) string {
	if name, ok := clanRankNames[rank]; ok {
		return name
	}
	return fmt.Sprintf("階級 %d", rank)
}

func clanRankClass(rank int16) string {
	switch rank {
	case 10, 4:
		return "gold"
	case 3, 9, 6:
		return "sky"
	default:
		return ""
	}
}

func className(c int16) string {
	if c >= 0 && int(c) < len(classNames) {
		return classNames[c]
	}
	return fmt.Sprintf("職業 %d", c)
}

func classCode(c int16) string {
	if c >= 0 && int(c) < len(classNames) {
		return fmt.Sprintf("c%d", c)
	}
	return "cx"
}

func castleName(id int32) string {
	if name, ok := castleNames[id]; ok {
		return name
	}
	return fmt.Sprintf("城堡 #%d", id)
}

var funcs = template.FuncMap{
	"className":     className,
	"classCode":     classCode,
	"castleName":    castleName,
	"clanRankName":  clanRankName,
	"clanRankClass": clanRankClass,
	"firstRune":     firstRune,
	"num":           formatNumber,
	"add64":         func(a, b int64) int64 { return a + b },
	"lawfulClass": func(v int32) string {
		switch {
		case v >= 500:
			return "lawful"
		case v <= -500:
			return "chaotic"
		default:
			return "neutral"
		}
	},
	"lawfulLabel": func(v int32) string {
		switch {
		case v >= 500:
			return "正義"
		case v <= -500:
			return "邪惡"
		default:
			return "中立"
		}
	},
	"signed": func(n int) string {
		if n == 0 {
			return "—"
		}
		return fmt.Sprintf("%+d", n)
	},
}

// formatNumber 加千分位。
func formatNumber(v any) string {
	s := fmt.Sprintf("%d", v)
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return sign + s
}

func newApp(logger *slog.Logger, cfg config, serverName string, st *store, gd *gameData) (*app, error) {
	a := &app{logger: logger, icons: noIcons{}, monsterImgs: noMonsterImages{}, cfg: cfg, serverName: serverName, store: st, data: gd, pages: map[string]*template.Template{}}
	if st != nil {
		a.owner = st.character
	}
	for _, page := range []string{"overview", "characters", "character", "itemflow", "clans", "clan", "items", "item", "monsters", "monster", "skills", "ipbans"} {
		t, err := template.New("layout.html").Funcs(funcs).
			ParseFS(templateFS, "templates/layout.html", "templates/"+page+".html")
		if err != nil {
			return nil, err
		}
		a.pages[page] = t
	}
	return a, nil
}

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.handle(a.overview))
	mux.HandleFunc("GET /characters", a.handle(a.characterList))
	mux.HandleFunc("GET /characters/{id}", a.handle(a.characterDetail))
	mux.HandleFunc("GET /characters/{id}/itemflow", a.handle(a.characterItemFlow))
	mux.HandleFunc("POST /characters/{id}/itemflow/restore", a.restoreItem)
	mux.HandleFunc("GET /clans", a.handle(a.clanList))
	mux.HandleFunc("GET /clans/{id}", a.handle(a.clanDetail))
	mux.HandleFunc("GET /items", a.handle(a.itemList))
	mux.HandleFunc("GET /items/{id}", a.handle(a.itemDetail))
	mux.HandleFunc("GET /monsters", a.handle(a.monsterList))
	mux.HandleFunc("GET /monsters/{id}", a.handle(a.monsterDetail))
	mux.HandleFunc("GET /skills", a.handle(a.skillList))
	mux.HandleFunc("GET /icons/{id}", a.icon)
	mux.HandleFunc("GET /mimg/{gfx}", a.monsterImage)
	mux.HandleFunc("GET /api/items", a.itemSearch)
	mux.HandleFunc("POST /characters/{id}/warehouse", a.addToWarehouse)
	mux.HandleFunc("POST /characters/{id}/warehouse/delete", a.removeFromWarehouse)
	mux.HandleFunc("POST /characters/{id}/bag/delete", a.removeFromBag)
	mux.HandleFunc("POST /characters/{id}/stats", a.editStats)
	mux.HandleFunc("POST /characters/{id}/buffs", a.editBuffs)
	mux.HandleFunc("POST /characters/{id}/ban", a.editBan)
	mux.HandleFunc("GET /ipbans", a.handle(a.ipBanList))
	mux.HandleFunc("POST /ipbans", a.editIPBan)
	mux.HandleFunc("GET /admin.js", serveAsset("text/javascript; charset=utf-8", adminJS))
	mux.HandleFunc("GET /tooltip.js", serveAsset("text/javascript; charset=utf-8", tooltipJS))
	mux.HandleFunc("GET /app.css", serveAsset("text/css; charset=utf-8", appCSS))
	mux.HandleFunc("GET /app.js", serveAsset("text/javascript; charset=utf-8", appJS))
	return a.guard(http.NewCrossOriginProtection().Handler(mux))
}

// guard：有設密碼就要求 Basic Auth；本機模式檢查 Host，阻擋 DNS rebinding。
func (a *app) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.cfg.Password != "" {
			_, pass, ok := r.BasicAuth()
			if !ok || subtle.ConstantTimeCompare([]byte(pass), []byte(a.cfg.Password)) != 1 {
				w.Header().Set("WWW-Authenticate", `Basic realm="l1jgo-web", charset="UTF-8"`)
				http.Error(w, "需要密碼", http.StatusUnauthorized)
				return
			}
		} else {
			host, _, err := net.SplitHostPort(r.Host)
			if err != nil {
				host = r.Host
			}
			if !isLoopback(net.JoinHostPort(strings.Trim(host, "[]"), "0")) {
				http.Error(w, "forbidden host", http.StatusForbidden)
				return
			}
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; script-src 'self'; connect-src 'self'; style-src 'self' 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (a *app) icon(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(strings.TrimSuffix(r.PathValue("id"), ".png"), 10, 32)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	data, err := a.icons.png(int32(id))
	if errors.Is(err, errNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		a.logger.Error("圖示讀取失敗", "id", id, "err", err)
		http.Error(w, "圖示讀取失敗", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(data)
}

type view struct {
	Title, ServerName, Nav string
	Admin                  bool // 已啟用管理功能
	Refresh                int
	Now                    string
	Data                   any
}

var errNotFound = errors.New("not found")

func (a *app) handle(fn func(context.Context, *http.Request) (string, view, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		page, v, err := fn(ctx, r)
		if errors.Is(err, errNotFound) || errors.Is(err, pgx.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err == nil {
			v.ServerName, v.Now, v.Admin = a.serverName, time.Now().Format("2006-01-02 15:04:05"), a.writer != nil
			var buf bytes.Buffer
			if err = a.pages[page].Execute(&buf, v); err == nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = buf.WriteTo(w)
				return
			}
		}
		a.logger.Error("頁面產生失敗", "path", r.URL.Path, "err", err)
		http.Error(w, "查詢失敗，詳見伺服器日誌", http.StatusInternalServerError)
	}
}

type bar struct {
	Label   string
	Count   int64
	Percent int
}

func bars(rows []countRow, label func(int32) string) []bar {
	var top int64
	for _, r := range rows {
		top = max(top, r.Count)
	}
	out := make([]bar, 0, len(rows))
	for _, r := range rows {
		out = append(out, bar{Label: label(r.Key), Count: r.Count, Percent: int(r.Count * 100 / max(top, 1))})
	}
	return out
}

type charView struct {
	charSummary
	MapName string
}

func (a *app) charViews(rows []charSummary) []charView {
	out := make([]charView, 0, len(rows))
	for _, c := range rows {
		out = append(out, charView{c, lookup(a.data.maps, int32(c.MapID))})
	}
	return out
}

type overviewPage struct {
	Stats           serverStats
	GameUp          bool
	GameAddr        string
	OnlineRate      string
	GoldBodyPct     int
	GoldWhPct       int
	Classes, Levels []bar
	ClassDonut      []donutSlice
	ClassTotal      int64
	Top             []charView
}

func (a *app) overview(ctx context.Context, _ *http.Request) (string, view, error) {
	stats, err := a.store.stats(ctx)
	if err != nil {
		return "", view{}, err
	}
	classes, err := a.store.classCounts(ctx)
	if err != nil {
		return "", view{}, err
	}
	levels, err := a.store.levelCounts(ctx)
	if err != nil {
		return "", view{}, err
	}
	top, err := a.store.characters(ctx, "", "", "", 10, 0)
	if err != nil {
		return "", view{}, err
	}
	onlineRate := "0.0%"
	if stats.Accounts > 0 {
		onlineRate = fmt.Sprintf("%.1f%%", float64(stats.OnlineAccounts)*100/float64(stats.Accounts))
	}
	totalGold := stats.Adena + stats.WarehouseAdena
	goldBodyPct := 0
	if totalGold > 0 {
		goldBodyPct = int(stats.Adena * 100 / totalGold)
	}
	donut, classTotal := buildClassDonut(classes)
	return "overview", view{Title: "系統狀態", Nav: "overview", Refresh: 30, Data: overviewPage{
		Stats:       stats,
		GameUp:      a.cfg.GameAddr != "" && a.probe.check(a.cfg.GameAddr),
		GameAddr:    a.cfg.GameAddr,
		OnlineRate:  onlineRate,
		GoldBodyPct: goldBodyPct,
		GoldWhPct:   100 - goldBodyPct,
		Classes: bars(classes, func(k int32) string {
			return className(int16(k))
		}),
		Levels:     bars(levels, func(k int32) string { return fmt.Sprintf("Lv %d–%d", max(k, 1), k+9) }),
		ClassDonut: donut,
		ClassTotal: classTotal,
		Top:        a.charViews(top),
	}}, nil
}

const charPageSize = 25

type sortHeader struct {
	Label  string
	Href   string
	Right  bool
	Active bool
	Dir    string // "asc"、"desc" 或 ""
}

func buildSortHeaders(basePath string, cols []charSortSpec, q, activeSort, activeDir string) []sortHeader {
	out := make([]sortHeader, 0, len(cols))
	for _, col := range cols {
		active := col.Key == activeSort
		nextDir := col.DefaultDir
		curDir := ""
		if active {
			curDir = activeDir
			if activeDir == "asc" {
				nextDir = "desc"
			} else {
				nextDir = "asc"
			}
		}
		v := url.Values{}
		if q != "" {
			v.Set("q", q)
		}
		v.Set("sort", col.Key)
		v.Set("dir", nextDir)
		out = append(out, sortHeader{
			Label:  col.Label,
			Href:   basePath + "?" + v.Encode(),
			Right:  col.Right,
			Active: active,
			Dir:    curDir,
		})
	}
	return out
}

func buildCharSortHeaders(q, activeSort, activeDir string) []sortHeader {
	return buildSortHeaders("/characters", charSortCols, q, activeSort, activeDir)
}

func buildListURL(basePath string, q url.Values, page int) string {
	v := make(url.Values, len(q)+1)
	for k, vals := range q {
		v[k] = vals
	}
	if page > 1 {
		v.Set("page", strconv.Itoa(page))
	}
	if len(v) == 0 {
		return basePath
	}
	return basePath + "?" + v.Encode()
}

func backTarget(target string) string {
	if target == "" || target == "/characters" {
		return ""
	}
	return target
}

// safeBackURL 只允許站內的角色名冊或血盟成員清單路徑，避免開放重導向。
func safeBackURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "" || u.Host != "" {
		return "/characters"
	}
	if u.Path != "/characters" && !strings.HasPrefix(u.Path, "/clans/") {
		return "/characters"
	}
	return u.RequestURI()
}

type charactersPage struct {
	Q           string
	Sort        string
	Dir         string
	SortHeaders []sortHeader
	BackTarget  string
	Rows        []charView
	Total       int
	Pager       pager
}

func (a *app) characterList(ctx context.Context, r *http.Request) (string, view, error) {
	query := r.URL.Query()
	q := strings.TrimSpace(query.Get("q"))
	sortKey, sortDir, _ := normalizeCharSort(
		strings.ToLower(strings.TrimSpace(query.Get("sort"))),
		strings.ToLower(strings.TrimSpace(query.Get("dir"))),
	)
	page, _ := strconv.Atoi(query.Get("page"))
	total, err := a.store.characterCount(ctx, q)
	if err != nil {
		return "", view{}, err
	}
	pagerQuery := url.Values{}
	if q != "" {
		pagerQuery.Set("q", q)
	}
	if sortKey != "" {
		pagerQuery.Set("sort", sortKey)
		pagerQuery.Set("dir", sortDir)
	}
	pg := newPagerSized("/characters", pagerQuery, page, total, charPageSize)
	offset := (pg.Page - 1) * charPageSize
	rows, err := a.store.characters(ctx, q, sortKey, sortDir, charPageSize, offset)
	if err != nil {
		return "", view{}, err
	}
	return "characters", view{Title: "角色", Nav: "characters", Data: charactersPage{
		Q: q, Sort: sortKey, Dir: sortDir,
		SortHeaders: buildCharSortHeaders(q, sortKey, sortDir),
		BackTarget:  backTarget(buildListURL("/characters", pagerQuery, pg.Page)),
		Rows:        a.charViews(rows), Total: total, Pager: pg,
	}}, nil
}

func (a *app) characterDetail(ctx context.Context, r *http.Request) (string, view, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 32)
	if err != nil {
		return "", view{}, errNotFound
	}
	c, err := a.store.character(ctx, int32(id))
	if err != nil {
		return "", view{}, err
	}
	inv, err := a.store.inventory(ctx, c.ID)
	if err != nil {
		return "", view{}, err
	}
	wh, err := a.store.warehouse(ctx, c.Account)
	if err != nil {
		return "", view{}, err
	}
	buffs, err := a.store.buffs(ctx, c.ID)
	if err != nil {
		return "", view{}, err
	}
	quests, err := a.store.quests(ctx, c.ID)
	if err != nil {
		return "", view{}, err
	}
	pets, err := a.store.pets(ctx, c.ID)
	if err != nil {
		return "", view{}, err
	}
	page := buildCharacterPage(a.data, c, inv, wh, buffs, quests, pets)
	page.ID = c.ID
	page.BackURL = safeBackURL(r.URL.Query().Get("back"))
	page.BackTarget = backTarget(page.BackURL)
	if a.writer != nil {
		page.Add = a.newAddForm(r.URL.Query())
		page.Edit = a.newStatForm(c, r.URL.Query())
		page.Ban = newBanForm(r.URL.Query())
		if a.buffEffect != nil {
			page.BuffEdit = a.newBuffForm(c, buffs, r.URL.Query())
		}
	}
	// 客戶端沒有的圖示就不輸出 <img>，避免破圖
	for _, list := range [][]itemView{page.Equipped, page.Bag, page.Warehouse} {
		for i := range list {
			if !a.icons.has(list[i].Icon) {
				list[i].Icon = 0
			}
		}
	}
	spells := a.icons.spells()
	for i := range page.Buffs {
		if icon := a.data.buffIcon(page.Buffs[i].SkillID, spells); a.icons.has(icon) {
			page.Buffs[i].Icon = icon
		}
	}
	return "character", view{Title: c.Name, Nav: "characters", Data: page}, nil
}

func (a *app) clanList(ctx context.Context, _ *http.Request) (string, view, error) {
	clans, err := a.store.clans(ctx)
	if err != nil {
		return "", view{}, err
	}
	return "clans", view{Title: "血盟", Nav: "clans", Data: clans}, nil
}

type clanMemberView struct {
	clanMemberRow
	MapName string
}

type clanDetailPage struct {
	Clan        clanRow
	Sort        string
	Dir         string
	SortHeaders []sortHeader
	BackTarget  string
	Members     []clanMemberView
	Total       int
	OnlineCount int
	Pager       pager
}

func (a *app) clanDetail(ctx context.Context, r *http.Request) (string, view, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 32)
	if err != nil {
		return "", view{}, errNotFound
	}
	clan, err := a.store.clan(ctx, int32(id))
	if err != nil {
		return "", view{}, err
	}
	query := r.URL.Query()
	sortKey, sortDir, _ := normalizeClanMemberSort(
		strings.ToLower(strings.TrimSpace(query.Get("sort"))),
		strings.ToLower(strings.TrimSpace(query.Get("dir"))),
	)
	page, _ := strconv.Atoi(query.Get("page"))
	total, online, err := a.store.clanMemberCounts(ctx, clan.ID)
	if err != nil {
		return "", view{}, err
	}
	basePath := fmt.Sprintf("/clans/%d", clan.ID)
	pagerQuery := url.Values{}
	if sortKey != "" {
		pagerQuery.Set("sort", sortKey)
		pagerQuery.Set("dir", sortDir)
	}
	pg := newPagerSized(basePath, pagerQuery, page, total, charPageSize)
	offset := (pg.Page - 1) * charPageSize
	rows, err := a.store.clanMembers(ctx, clan.ID, sortKey, sortDir, charPageSize, offset)
	if err != nil {
		return "", view{}, err
	}
	members := make([]clanMemberView, 0, len(rows))
	for _, m := range rows {
		members = append(members, clanMemberView{
			clanMemberRow: m,
			MapName:       lookup(a.data.maps, int32(m.MapID)),
		})
	}
	return "clan", view{Title: clan.Name, Nav: "clans", Data: clanDetailPage{
		Clan:        clan,
		Sort:        sortKey,
		Dir:         sortDir,
		SortHeaders: buildSortHeaders(basePath, clanMemberSortCols, "", sortKey, sortDir),
		BackTarget:  backTarget(buildListURL(basePath, pagerQuery, pg.Page)),
		Members:     members,
		Total:       total,
		OnlineCount: online,
		Pager:       pg,
	}}, nil
}

func (a *app) monsterImage(w http.ResponseWriter, r *http.Request) {
	gfx, err := strconv.ParseInt(strings.TrimSuffix(r.PathValue("gfx"), ".png"), 10, 32)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	data, err := a.monsterImgs.png(int32(gfx))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(data)
}
