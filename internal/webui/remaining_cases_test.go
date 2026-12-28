package webui

// 平常用不到、出事時才會走到的情況。

import (
	"context"
	"embed"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/scripting"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// block 在 path 放一個目錄，讓程式讀不了也寫不了同名的檔案。
func block(t *testing.T, path string) string {
	t.Helper()
	check(t, os.MkdirAll(path, 0o700))
	return path
}

func writeFile(t *testing.T, path string, content []byte) {
	t.Helper()
	check(t, os.MkdirAll(filepath.Dir(path), 0o700))
	check(t, os.WriteFile(path, content, 0o600))
}

// allIcons 每個圖示都有，png 一律失敗。
type allIcons struct{}

func (allIcons) has(id int32) bool         { return id > 0 }
func (allIcons) png(int32) ([]byte, error) { return nil, errors.New("讀不到") }
func (allIcons) spells() []int32           { return slices.Repeat([]int32{70}, 50) }

func TestTooltipLimits(t *testing.T) {
	tip := buildTooltip(itemTemplate{Category: "weapon", SafeEnchant: -1, MinLevel: 20, MaxLevel: 45, HasteItem: true}, 0, 1, "")
	for _, want := range []tipLine{{"安定值", "不可衝裝"}, {"需求等級", "20 以上"}, {"等級上限", "45 以下"}} {
		if !slices.Contains(tip.Base, want) {
			t.Errorf("沒有顯示 %v：%v", want, tip.Base)
		}
	}
	if !slices.Contains(tip.Bonus, "加速效果") {
		t.Errorf("沒有顯示加速效果：%v", tip.Bonus)
	}
}

func TestLookupsWithNothingToFind(t *testing.T) {
	if isLoopback("沒有連接埠") {
		t.Error("格式不對的位址不算本機")
	}
	if (*catalog)(nil).monster(1) != nil || (*catalog)(nil).gfxIDs() != nil {
		t.Error("沒有圖鑑時查不到怪物")
	}
	c := &catalog{spawns: map[int32][]spawnSpot{}}
	if c.addSpawn(0, spawnSpot{}, 1, 1); len(c.spawns) != 0 {
		t.Error("沒有編號的重生點不要")
	}
	if got := (&skillCatalog{}).learnLevel(1, 0); got != 0 {
		t.Errorf("查不到等級：%d", got)
	}
	if got := lookupItem(nil, 5); got != "#5" {
		t.Errorf("不認得的道具：%s", got)
	}
	if ids := (character{KnownSpells: []byte("壞")}).spellIDs(); ids != nil {
		t.Errorf("壞掉的魔法清單：%v", ids)
	}
	if got := rejected("input").Error(); got != "input" {
		t.Error(got)
	}
	if pg := newPager("/items", nil, 2, 60); pg.Prev != "/items" {
		t.Errorf("回第一頁：%s", pg.Prev)
	}
	if hits := searchItems(map[int32]itemTemplate{1: {ItemID: 1}}, "1", "", allIcons{}.has); len(hits) != 0 {
		t.Errorf("沒有名稱的道具不要列出來：%v", hits)
	}
	if hp, mp := levelUpGain(character{ClassType: 1}, 18, 9, 100, 10); hp <= 0 || mp < 0 {
		t.Errorf("升一級加 %d／%d", hp, mp)
	}
	page := buildCharacterPage(&gameData{}, character{}, []itemRow{{ItemID: 1, Equipped: true, Slot: 99}}, []warehouseRow{{Type: 4}}, nil, nil, nil)
	if !slices.ContainsFunc(page.Equipped, func(v itemView) bool { return v.Slot == "欄位 99" }) || page.Warehouse[0].Slot != "精靈倉庫" {
		t.Errorf("裝備=%+v 倉庫=%+v", page.Equipped, page.Warehouse)
	}
}

func TestOptionalTextFiles(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "沒有")
	desc := filepath.Join(t.TempDir(), "desc.tbl") // 說明檔是客戶端內容，不在專案裡，不能靠它在不在
	writeFile(t, desc, []byte("5 發光的劍\n不是說明\n"))
	if m, err := loadItemDesc(desc); err != nil || len(m) != 1 || m[5] != "發光的劍" {
		t.Errorf("說明 = %v, err = %v", m, err)
	}
	if m, err := loadItemDesc(missing); err != nil || m == nil {
		t.Errorf("道具說明是選用的：%v", err)
	}
	if m, err := loadSkillTexts(missing); err != nil || m == nil {
		t.Errorf("技能說明是選用的：%v", err)
	}
	for _, rel := range []string{itemDescFile, skillDescFile} {
		dir := copyGameFiles(t)
		check(t, os.RemoveAll(filepath.Join(dir, rel)))
		block(t, filepath.Join(dir, rel))
		if _, err := loadGameData(dir); err == nil {
			t.Errorf("%s 讀不了要回錯誤", rel)
		}
	}
}

func TestSpriteFilesThatCannotBeUsed(t *testing.T) {
	type ent = struct {
		name         string
		offset, size uint32
	}
	spr := buildSpr([]byte{0, 0, 0, 0, 0})
	n := uint32(len(spr))
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "Sprite.idx"), idxFor(ent{"5-0.spr", 0, n}, ent{"6-0.spr", 9999, n}, ent{"7.spr", 0, n}, ent{"x-0.spr", 0, n}))
	writeFile(t, filepath.Join(dir, "Sprite.pak"), spr)
	writeFile(t, filepath.Join(dir, "Sprite00.idx"), []byte{1, 2})
	writeFile(t, filepath.Join(dir, "Sprite01.idx"), idxFor(ent{"8-0.spr", 0, n})) // 沒有對應的 pak
	s, err := openSpriteStore(dir)
	check(t, err)
	if raw, err := s.png(5); err != nil || len(raw) == 0 {
		t.Errorf("讀不到 5 號：%v", err)
	}
	if !s.has(5) || s.has(6) || s.has(7) || s.has(8) {
		t.Error("只有 5 號讀得到")
	}

	out := t.TempDir()
	block(t, filepath.Join(out, monsterImageDir, "5.png"))
	if _, _, err := exportMonsterImages(s, []int32{5}, out); err == nil {
		t.Error("寫不進去要回錯誤")
	}
	file := filepath.Join(t.TempDir(), "file")
	writeFile(t, file, nil)
	if _, _, err := exportMonsterImages(s, nil, file); err == nil {
		t.Error("建不了目錄要回錯誤")
	}
	empty := t.TempDir()
	block(t, filepath.Join(empty, monsterImageDir))
	if openDirMonsterImages(empty) != nil {
		t.Error("目錄裡沒有圖就當成沒有")
	}
	bad := t.TempDir()
	block(t, filepath.Join(bad, "Sprite.idx"))
	if _, err := openSpriteStore(bad); err == nil {
		t.Error("索引讀不了要回錯誤")
	}

	a := &app{monsterImgs: s}
	if a.monsterGfx(&monster{NpcTemplate: data.NpcTemplate{GfxID: 5}}) != 5 || a.monsterGfx(&monster{NpcTemplate: data.NpcTemplate{GfxID: 6}}) != 0 {
		t.Error("有圖的怪物才顯示")
	}
}

func TestIconExportFailures(t *testing.T) {
	dir := t.TempDir()
	tbt := []byte{0, 0, 1, 1, 1, 0, 1, 0x00, 0x7c}
	type ent = struct {
		name         string
		offset, size uint32
	}
	writeFile(t, filepath.Join(dir, "Sprite.idx"), idxFor(ent{"7.tbt", 0, 9}, ent{spellIconFile, 0, 2}))
	writeFile(t, filepath.Join(dir, "Sprite.pak"), tbt)
	src, err := openIconStore(dir)
	check(t, err)
	for _, name := range []string{spellIconFile, "7.png"} {
		out := t.TempDir()
		block(t, filepath.Join(out, name))
		if _, _, err := exportIcons(src, out); err == nil {
			t.Errorf("%s 寫不進去要回錯誤", name)
		}
	}
	if _, err := openDirIcons("\x00"); err == nil {
		t.Error("不能用的目錄名稱要回錯誤")
	}

	a := &app{logger: slog.New(slog.DiscardHandler), icons: allIcons{}}
	r := httptest.NewRequest(http.MethodGet, "/icons/7.png", nil)
	r.SetPathValue("id", "7.png")
	w := httptest.NewRecorder()
	if a.icon(w, r); w.Code != http.StatusInternalServerError {
		t.Errorf("讀不到圖示檔 %d", w.Code)
	}
}

func TestRunStopsWhenSomethingIsUnusable(t *testing.T) {
	for _, env := range []string{"L1JGO_WEB_PASSWORD", "L1JGO_WEB_ADMIN_PASSWORD", "L1JGO_WEB_ADDR", "L1JGO_GAME_DIR", "L1JGO_CLIENT_DIR", "L1JGO_ICONS_DIR"} {
		t.Setenv(env, "")
	}
	t.Setenv("L1JGO_CONFIG", writeGameConfig(t, "127.0.0.1:1"))
	t.Setenv("L1JGO_WEB_DSN", "postgres://%zz")
	run := func(args ...string) error {
		return Run(t.Context(), slog.New(slog.DiscardHandler), append(args, "-addr", "127.0.0.1:0"))
	}
	fails := func(name, want string, args ...string) {
		t.Helper()
		if err := run(args...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s：%v，應該提到「%s」", name, err, want)
		}
	}
	fails("資料庫位址寫錯", "建立資料庫連線池", "-game-dir", "../..")
	t.Setenv("L1JGO_WEB_ADMIN_PASSWORD", "x")
	fails("資料庫位址寫錯、有管理功能", "建立寫入連線池", "-game-dir", "../..")
	t.Setenv("L1JGO_WEB_ADMIN_PASSWORD", "")

	// 匯出：沒有遊戲資料、客戶端沒有怪物圖、怪物圖寫不進去
	client := fakeClient(t)
	if err := run("-export-icons", "-client-dir", client, "-icons-dir", t.TempDir(), "-game-dir", t.TempDir()); err == nil {
		t.Error("沒有遊戲資料要回錯誤")
	}
	iconsOnly := t.TempDir()
	writeFile(t, filepath.Join(iconsOnly, "Sprite.idx"), idxFor(struct {
		name         string
		offset, size uint32
	}{"7.tbt", 0, 9}))
	if err := run("-export-icons", "-client-dir", iconsOnly, "-icons-dir", t.TempDir(), "-game-dir", "../.."); err != nil {
		t.Errorf("客戶端沒有怪物圖不算失敗：%v", err)
	}
	taken := t.TempDir()
	writeFile(t, filepath.Join(taken, monsterImageDir), nil)
	if err := run("-export-icons", "-client-dir", client, "-icons-dir", taken, "-game-dir", "../.."); err == nil {
		t.Error("怪物圖寫不進去要回錯誤")
	}

	dsn, _ := testSchemaDSN(t)
	t.Setenv("L1JGO_WEB_DSN", dsn)
	badIcons := t.TempDir()
	writeFile(t, filepath.Join(badIcons, "1.png"), nil)
	fails("沒有怪物圖", "載入怪物圖片", "-game-dir", "../..", "-icons-dir", badIcons, "-client-dir", t.TempDir())
	block(t, filepath.Join(badIcons, spellIconFile))
	fails("圖示對照表讀不了", "載入道具圖示", "-game-dir", "../..", "-icons-dir", badIcons)
	saved := templateFS
	defer func() { templateFS = saved }()
	templateFS = embed.FS{}
	fails("頁面樣板不見", "載入頁面樣板", "-game-dir", "../..")
}

func TestEncyclopediaShowsEverything(t *testing.T) {
	t.Parallel()
	gd, err := loadGameData("../..")
	check(t, err)
	a, err := newApp(slog.New(slog.DiscardHandler), config{}, "test", nil, gd)
	check(t, err)
	a.icons = allIcons{}
	drop := data.DropItem{ItemID: 1, Min: 1, Max: 1, Chance: 10000, EnchantLevel: 3}
	mob := gd.cat.monsters[0]
	mob.FireRes, mob.PoisonAtk = 10, 1
	gd.cat.dropsByMob[mob.NpcID] = []data.DropItem{drop}
	gd.cat.droppedBy[1] = []dropSource{{MobID: mob.NpcID, Min: 1, Max: 1, EnchantLevel: 3}}
	open := func(page func(context.Context, *http.Request) (string, view, error), id string) any {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.SetPathValue("id", id)
		_, v, err := page(t.Context(), r)
		check(t, err)
		return v.Data
	}
	item := open(a.itemDetail, "1").(itemPage)
	if item.Icon != gd.items[1].InvGfx || item.Drops[0].EnchantNotice != "+3" {
		t.Errorf("道具頁 %+v", item)
	}
	m := open(a.monsterDetail, formatNumberPlain(mob.NpcID)).(monsterPage)
	if !slices.Contains(m.Resist, tipLine{"火抗", "10"}) || !slices.Contains(m.Flags, "攻擊附帶傷害毒") || m.Drops[0].Icon != gd.items[1].InvGfx || m.Drops[0].EnchantNotice != "+3" {
		t.Errorf("怪物頁 %+v", m)
	}
}

func formatNumberPlain(n int32) string { return strings.ReplaceAll(formatNumber(int64(n)), ",", "") }

func TestBuffsWithoutDefinition(t *testing.T) {
	a := &app{data: &gameData{}, buffEffect: func(int, int) *scripting.BuffEffect { return nil }}
	if _, ok := a.buffDef(3, character{}); ok {
		t.Error("沒有定義的狀態不能加")
	}
	if f := a.newBuffForm(character{}, nil, url.Values{"bmsg": {"conflict"}}); f.Message == "" || len(f.Conflicts) != 0 {
		t.Errorf("說不出是哪幾個衝突時也要有提示：%+v", f)
	}
	a.buffEffect = func(id, _ int) *scripting.BuffEffect { return &scripting.BuffEffect{AC: -1, Exclusions: []int{id}} }
	a.newBuffForm(character{}, nil, nil) // 寫著和自己互斥的不算

	fast := func(id int32, other int) buffInsert {
		return buffInsert{SkillID: id, Effect: scripting.BuffEffect{BraveSpeed: 1, Exclusions: []int{other}}}
	}
	if got := a.findBuffConflicts([]buffInsert{fast(1, 2), fast(2, 1)}); len(got) != 1 || got[0].Reason != "攻擊加速" {
		t.Errorf("同一組衝突只列一次：%+v", got)
	}
}

func TestAdminRequestsThatGoNowhere(t *testing.T) {
	post := func(a *app, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, r)
		return w
	}
	a := newAddApp(t, &fakeWarehouse{})
	if w := post(a, "/characters/7/buffs", "password=s3cret"); w.Code != http.StatusNotFound {
		t.Errorf("沒有狀態資料時 %d", w.Code)
	}
	a.buffEffect = fakeBuffs
	if w := post(a, "/characters/7/buffs", "password=s3cret&buff=x"); !strings.Contains(w.Header().Get("Location"), "bmsg=input") {
		t.Errorf("看不懂的狀態 %s", w.Header().Get("Location"))
	}
	if w := post(a, "/characters/7/stats", "%zz"); w.Code != http.StatusBadRequest {
		t.Errorf("表單壞掉 %d", w.Code)
	}
	for _, path := range []string{"buffs", "stats"} {
		if w := post(a, "/characters/abc/"+path, ""); w.Code != http.StatusNotFound {
			t.Errorf("%s 角色編號錯誤 %d", path, w.Code)
		}
	}
	a.owner = func(context.Context, int32) (character, error) { return character{}, pgx.ErrNoRows }
	form := url.Values{"password": {"s3cret"}, "row": {"1"}}
	if w := postRemove(a, form); w.Code != http.StatusNotFound {
		t.Errorf("刪倉庫：角色不存在 %d", w.Code)
	}
	if w := postBagRemove(a, form); w.Code != http.StatusNotFound {
		t.Errorf("刪背包：角色不存在 %d", w.Code)
	}
	// 查得到角色，要刪的時候才被刪掉
	a = newAddApp(t, &fakeWarehouse{err: pgx.ErrNoRows})
	if w := postBagRemove(a, form); w.Code != http.StatusNotFound {
		t.Errorf("刪背包：角色剛被刪掉 %d", w.Code)
	}
}

func TestOverviewAsksGameServerOncePerMinute(t *testing.T) {
	var p portProbe
	addr := freeAddr(t)
	if p.check(addr) {
		t.Fatal("沒有人在聽")
	}
	at := p.at
	if p.check(addr) || p.at != at {
		t.Error("一分鐘內要用上一次的結果")
	}
}

// 寫到一半才失敗時，前面寫的也要取消。
func TestWritesFailAtEveryStep(t *testing.T) {
	dsn, db := testSchemaDSN(t)
	hero := seed(t, db)
	ctx := t.Context()
	w, err := newPGWriter(ctx, dsn)
	check(t, err)
	defer w.pool.Close()
	exec := func(sql string) {
		t.Helper()
		_, err := db.Pool.Exec(ctx, sql)
		check(t, err)
	}
	exec(`CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected'; END $$`)
	refuse := func(table, event string, op func() error) {
		t.Helper()
		exec(`CREATE TRIGGER refuse BEFORE ` + event + ` ON ` + table + ` EXECUTE FUNCTION refuse()`)
		if op() == nil {
			t.Errorf("%s %s 失敗要回錯誤", event, table)
		}
		exec(`DROP TRIGGER refuse ON ` + table)
	}
	owner := character{ID: hero, Account: "e2eacc", Name: "端到端勇者"}
	add := func(stack bool) error {
		return w.add(ctx, []warehouseAdd{{Account: "e2eacc", Type: whPersonal, ItemID: 40308, Count: 1, Bless: 1, Stackable: stack}})
	}
	bag := func() error { _, err := w.removeBag(ctx, hero, []int32{1}); return err }
	refuse("warehouse_items", "INSERT", func() error { return add(false) })
	refuse("character_items", "DELETE", bag)
	refuse("character_buffs", "DELETE", func() error { return w.setBuffs(ctx, hero, buffChange{}) })
	refuse("character_buffs", "UPDATE", func() error { return w.setBuffs(ctx, hero, buffChange{Retime: []int32{43}}) })
	refuse("character_buffs", "INSERT", func() error { return w.setBuffs(ctx, hero, buffChange{Add: []buffInsert{{SkillID: 1}}}) })
	exec(`DROP FUNCTION item_flow_open(date)`)
	if bag() == nil {
		t.Error("今天的流向紀錄準備不了要回錯誤")
	}

	// 同名函式參數完全相符，會蓋過系統內建的
	exec(`CREATE FUNCTION pg_advisory_xact_lock(int) RETURNS void LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected'; END $$`)
	w.pool.Reset() // 舊連線還記著原本的函式
	_, removeErr := w.remove(ctx, "e2eacc", []int32{1})
	if add(true) == nil || removeErr == nil || w.restoreFlow(ctx, owner, 1, nil) == nil {
		t.Error("排不到隊要回錯誤")
	}
	exec(`DROP FUNCTION pg_advisory_xact_lock(int)`)
	exec(`ALTER TABLE warehouse_items RENAME COLUMN bless TO gone`)
	if add(true) == nil {
		t.Error("查不到原本那一疊要回錯誤")
	}
	var left int
	check(t, db.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM warehouse_items) + (SELECT count(*) FROM character_items) + (SELECT count(*) FROM character_buffs)`).Scan(&left))
	if left != 5 {
		t.Errorf("失敗的寫入留下變動：剩 %d 筆", left)
	}
}

func TestPagesReportEachMissingPart(t *testing.T) {
	dsn, db := testSchemaDSN(t)
	hero := seed(t, db)
	ctx := t.Context()
	st, err := newStore(ctx, dsn)
	check(t, err)
	defer st.pool.Close()
	a, err := newApp(slog.New(slog.DiscardHandler), config{}, "test", st, &gameData{items: map[int32]itemTemplate{40308: {ItemID: 40308, Name: "金幣"}}})
	check(t, err)
	a.icons = allIcons{}
	open := func(page func(context.Context, *http.Request) (string, view, error), query string) (view, error) {
		r := httptest.NewRequest(http.MethodGet, "/?q="+url.QueryEscape(query), nil)
		r.SetPathValue("id", formatNumberPlain(hero))
		_, v, err := page(ctx, r)
		return v, err
	}
	v, err := open(a.characterDetail, "")
	check(t, err)
	if buffs := v.Data.(characterPage).Buffs; len(buffs) != 1 || buffs[0].Icon != 70 {
		t.Errorf("角色頁的狀態 %+v", buffs)
	}
	if ids := a.data.itemIDsByName("金"); !slices.Equal(ids, []int32{40308}) {
		t.Errorf("用名稱找道具：%v", ids)
	}

	rename := func(table, from, to string) {
		t.Helper()
		_, err := db.Pool.Exec(ctx, `ALTER TABLE `+table+` RENAME COLUMN `+from+` TO `+to)
		check(t, err)
	}
	for _, tt := range []struct {
		page          func(context.Context, *http.Request) (string, view, error)
		table, column string
	}{
		{a.overview, "characters", "class_type"}, {a.overview, "characters", "level"}, {a.overview, "characters", "exp"},
		{a.characterList, "characters", "exp"},
		{a.characterDetail, "character_pets", "hpmax"}, {a.characterItemFlow, "item_flow", "reason"},
	} {
		if _, err := open(tt.page, "金"); err != nil {
			t.Fatalf("%s.%s 還在時就失敗：%v", tt.table, tt.column, err)
		}
		rename(tt.table, tt.column, "gone")
		if _, err := open(tt.page, "金"); err == nil {
			t.Errorf("少了 %s.%s，頁面要回錯誤而不是顯示一半", tt.table, tt.column)
		}
		rename(tt.table, "gone", tt.column)
	}
	var clanID int32
	check(t, db.Pool.QueryRow(ctx, `SELECT clan_id FROM clans WHERE clan_name = '端到端血盟'`).Scan(&clanID))
	openClan := func() error {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.SetPathValue("id", formatNumberPlain(clanID))
		_, _, err := a.clanDetail(ctx, r)
		return err
	}
	for _, tt := range []struct{ table, column string }{
		{"accounts", "online"},
		{"clan_members", "rank"},
	} {
		if err := openClan(); err != nil {
			t.Fatalf("clanDetail %s.%s 還在時就失敗：%v", tt.table, tt.column, err)
		}
		rename(tt.table, tt.column, "gone")
		if err := openClan(); err == nil {
			t.Errorf("clanDetail 少了 %s.%s，頁面要回錯誤而不是顯示一半", tt.table, tt.column)
		}
		rename(tt.table, "gone", tt.column)
	}
}
