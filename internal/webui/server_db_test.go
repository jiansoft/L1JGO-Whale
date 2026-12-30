package webui

// 端到端：在臨時 schema 放一組資料，實際啟動 Run()，逐頁瀏覽並送出三種管理表單。
// 需要資料庫：設定 L1JGO_TEST_DSN 才執行。

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	gameconf "github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// e2eSchemaName 每個測試用自己的 schema：固定名稱會讓同時執行的測試程序（例如兩個 go test）互相刪除對方的資料表。
func e2eSchemaName() string {
	return fmt.Sprintf("webui_e2e_%d_%d", os.Getpid(), time.Now().UnixNano())
}

// testSchemaDSN 建立全新的 schema、跑正式 migrations，回傳指向它的 DSN。
func testSchemaDSN(t *testing.T) (string, *persist.DB) {
	t.Helper()
	dsn := os.Getenv("L1JGO_TEST_DSN")
	if dsn == "" {
		t.Skip("未設定 L1JGO_TEST_DSN")
	}
	e2eSchema := e2eSchemaName()
	switch {
	case !strings.Contains(dsn, "://"):
		dsn += " search_path=" + e2eSchema
	case strings.Contains(dsn, "?"):
		dsn += "&search_path=" + e2eSchema
	default:
		dsn += "?search_path=" + e2eSchema
	}
	db, err := persist.NewDB(t.Context(), gameconf.DatabaseConfig{DSN: dsn, MaxOpenConns: 4}, zap.NewNop())
	if err != nil {
		t.Fatal("連線失敗") // 不印出 err，避免帶出 DSN
	}
	exec := func(sql string) {
		if _, err := db.Pool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DROP SCHEMA IF EXISTS ` + e2eSchema + ` CASCADE`)
	exec(`CREATE SCHEMA ` + e2eSchema)
	t.Cleanup(func() {
		exec(`DROP SCHEMA IF EXISTS ` + e2eSchema + ` CASCADE`)
		db.Close()
	})
	if err := persist.RunMigrations(t.Context(), db.Pool); err != nil {
		t.Fatal(err)
	}
	return dsn, db
}

func seed(t *testing.T, db *persist.DB) int32 {
	t.Helper()
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := persist.NewAccountRepo(db).Create(ctx, "e2eacc", "pw-123456", "", "")
	check(err)
	hero := &persist.CharacterRow{AccountName: "e2eacc", Name: "端到端勇者", ClassType: 3, Level: 52, Exp: 1,
		Str: 12, Dex: 12, Con: 14, Wis: 18, Cha: 12, Intel: 18, HP: 300, MaxHP: 400, MP: 200, MaxMP: 300,
		X: 33000, Y: 33000, MapID: 4, Lawful: 32767, Food: 100}
	check(persist.NewCharacterRepo(db).Create(ctx, hero))
	evil := &persist.CharacterRow{AccountName: "e2eacc", Name: "邪惡路人", Level: 1, Lawful: -1000, MapID: 9999}
	check(persist.NewCharacterRepo(db).Create(ctx, evil))
	check(persist.NewCharacterRepo(db).SaveKnownSpells(ctx, hero.Name, []int32{1, 4, 43}))

	inv := world.NewInventory()
	equip := &world.Equipment{}
	sword := inv.AddItemWithID(600_000_001, 1, 1, "", 0, 0, false, 0)
	sword.Equipped, sword.EnchantLvl, sword.AttrEnchantKind, sword.AttrEnchantLevel = true, 9, 2, 3
	equip.Set(world.SlotWeapon, sword)
	inv.AddItemWithID(600_000_002, 40308, 1234567, "", 0, 0, true, 1)
	inv.AddItemWithID(600_000_003, 999_999, 1, "", 0, 0, false, 2) // 資料表沒有的道具
	check(persist.NewItemRepo(db).SaveInventory(ctx, hero.ID, inv, equip))
	check(persist.NewWarehouseRepo(db).Present(ctx, []string{"e2eacc"}, persist.WarehouseItem{CharName: hero.Name, WhType: 3, ItemID: 40308, Count: 5, Bless: 1}, true))
	check(persist.NewBuffRepo(db).SaveBuffs(ctx, hero.ID, []persist.BuffRow{{SkillID: 43, RemainingTime: 3700}}))
	check(persist.NewQuestRepo(db).SetStep(ctx, hero.ID, 1, 2))
	check(persist.NewQuestRepo(db).SetStep(ctx, hero.ID, 2, 255))
	check(persist.NewPetRepo(db).Save(ctx, &persist.PetRow{ItemObjID: 600_000_003, NpcID: 45034, Name: "小狼", Level: 5, HP: 1, MaxHP: 2}))
	_, err = persist.NewClanRepo(db).CreateClan(ctx, hero.ID, hero.Name, "端到端血盟", 1)
	check(err)
	return hero.ID
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

func writeGameConfig(t *testing.T, gameAddr string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "server.toml")
	body := fmt.Sprintf("[server]\nname = \"端到端伺服器\"\n[network]\nbind_address = %q\n", gameAddr)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// fakeClient 建立只有一個圖示的客戶端目錄。
func fakeClient(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	tbt := []byte{0, 0, 1, 1, 1, 0, 1, 0x00, 0x7c}
	// 兩筆：道具圖示 7.tbt 和怪物圖 5-0.spr（怪物圖鑑啟動時至少要找到一筆怪物圖）
	idx := binary.LittleEndian.AppendUint32(nil, 2)
	for _, file := range []string{"7.tbt", "5-0.spr"} {
		idx = binary.LittleEndian.AppendUint32(idx, 0)
		name := [20]byte{}
		copy(name[:], file)
		idx = append(idx, name[:]...)
		idx = binary.LittleEndian.AppendUint32(idx, uint32(len(tbt)))
	}
	for file, data := range map[string][]byte{"Sprite.idx": idx, "Sprite.pak": tbt} {
		if err := os.WriteFile(filepath.Join(dir, file), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestRunEndToEnd(t *testing.T) {
	dsn, db := testSchemaDSN(t)
	heroID := seed(t, db)

	game, err := net.Listen("tcp", "127.0.0.1:0") // 假的遊戲伺服器，讓狀態頁顯示上線
	if err != nil {
		t.Fatal(err)
	}
	defer game.Close()

	t.Setenv("L1JGO_WEB_DSN", dsn)
	t.Setenv("L1JGO_CONFIG", writeGameConfig(t, game.Addr().String()))
	t.Setenv("L1JGO_WEB_PASSWORD", "")
	t.Setenv("L1JGO_WEB_ADMIN_PASSWORD", "e2e-admin")

	logs := &syncBuffer{}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("伺服器日誌：\n%s", logs.String())
		}
	})
	addr := freeAddr(t)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, slog.New(slog.NewTextHandler(logs, nil)), []string{"-addr", addr, "-game-dir", "../..",
			"-icons-dir", filepath.Join(t.TempDir(), "none"), "-client-dir", fakeClient(t)})
	}()
	base := "http://" + addr
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	waitUp(t, client, base+"/tooltip.js", done)

	get := func(path string, wantCode int) string {
		t.Helper()
		res, err := client.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != wantCode {
			t.Fatalf("GET %s = %d: %s", path, res.StatusCode, body)
		}
		return string(body)
	}
	post := func(path string, form url.Values) string {
		t.Helper()
		res, err := client.PostForm(base+path, form)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusSeeOther {
			return res.Status
		}
		return res.Header.Get("Location")
	}
	contains := func(body string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Fatalf("頁面缺少 %q", want)
			}
		}
	}

	hero := fmt.Sprintf("/characters/%d", heroID)
	contains(get("/", 200), "端到端伺服器", "端到端勇者")
	contains(get("/characters", 200), "端到端勇者", "邪惡路人", "力量", "敏捷", "體質", "精神", "智力", "魅力")
	contains(get("/characters?sort=level&dir=asc&page=1", 200), "端到端勇者", "邪惡路人")
	strDesc := get("/characters?sort=str&dir=desc&page=1", 200)
	if strings.Index(strDesc, "端到端勇者") > strings.Index(strDesc, "邪惡路人") {
		t.Fatalf("sort=str&dir=desc 順序錯誤")
	}
	conAsc := get("/characters?sort=con&dir=asc&page=1", 200)
	if strings.Index(conAsc, "邪惡路人") > strings.Index(conAsc, "端到端勇者") {
		t.Fatalf("sort=con&dir=asc 順序錯誤")
	}
	contains(get("/characters?q="+url.QueryEscape("勇者"), 200), "端到端勇者")
	contains(get(hero, 200), "端到端勇者", "1,234,567", "小狼", `href="/characters"`, "返回清單")
	backTarget := "/characters?dir=desc&q=" + url.QueryEscape("勇者") + "&sort=str"
	backParam := url.Values{"back": {backTarget}}.Encode()
	contains(get(hero+"?"+backParam, 200), "返回清單", `dir=desc&amp;q=%E5%8B%87%E8%80%85&amp;sort=str`)
	contains(get(hero+"/itemflow?"+backParam, 200), "返回角色", `back=`)
	contains(get("/clans", 200), "端到端血盟")
	var clanID int32
	if err := db.Pool.QueryRow(ctx, `SELECT clan_id FROM clans WHERE clan_name = '端到端血盟'`).Scan(&clanID); err != nil {
		t.Fatal(err)
	}
	contains(get(fmt.Sprintf("/clans/%d", clanID), 200), "端到端血盟", "端到端勇者", "君主")
	contains(get(fmt.Sprintf("/clans/%d?sort=level&dir=desc&page=1", clanID), 200), "端到端血盟", "端到端勇者")
	get("/clans/999999", 404)
	get("/clans/abc", 404)
	flow := hero + "/itemflow"
	contains(get(flow, 200), "沒有符合的紀錄")
	if err := persist.NewItemFlowRepo(db).Insert(ctx, []persist.ItemFlowRow{
		{At: time.Now(), CharID: heroID, CharName: "端到端勇者", ObjID: 501, ItemID: 40308, Delta: 1234, CountAfter: 5678, Reason: "打怪掉落", Other: "測試怪物", X: 1, Y: 2},
		{At: time.Now(), CharID: heroID, ObjID: 502, ItemID: 40308, EnchantFrom: 3, Enchant: 4, Reason: "使用道具"},
		{At: time.Now(), CharID: heroID, ObjID: 503, ItemID: 40308, Delta: -1, Enchant: 7, Reason: "強化失敗消失"},
	}); err != nil {
		t.Fatal(err)
	}
	contains(get(flow, 200), "1,234", "5,678", "打怪掉落", "測試怪物", "(1, 2)", "3 → ", "強化失敗消失", ">-1<")
	contains(get(flow+"?q="+url.QueryEscape("沒有這種道具"), 200), "沒有符合的紀錄")
	// 補回：7 級道具被強化失敗弄不見，放回個人倉庫；同一筆只能一次
	var flowID int64
	if err := db.Pool.QueryRow(ctx, `SELECT id FROM item_flow WHERE obj_id = 503`).Scan(&flowID); err != nil {
		t.Fatal(err)
	}
	restore := url.Values{"flow": {strconv.FormatInt(flowID, 10)}, "password": {"wrong"}, "q": {"金"}}
	if loc := post(flow+"/restore", restore); !strings.Contains(loc, "msg=password") || !strings.Contains(loc, "q=") {
		t.Fatalf("密碼錯誤 loc=%s", loc)
	}
	restore.Set("password", "e2e-admin")
	for _, want := range []string{"msg=restored", "msg=gone"} {
		if loc := post(flow+"/restore", restore); !strings.Contains(loc, want) {
			t.Fatalf("補回 loc=%s，應為 %s", loc, want)
		}
	}
	contains(get(flow+"?msg=restored", 200), "已放進個人倉庫", "已補回")
	if loc := post(flow+"/restore", url.Values{"flow": {"x"}, "password": {"e2e-admin"}}); !strings.Contains(loc, "msg=input") {
		t.Fatalf("編號錯誤 loc=%s", loc)
	}
	if got := post("/characters/999999/itemflow/restore", restore); !strings.HasPrefix(got, "404") {
		t.Fatalf("不存在的角色 %s", got)
	}
	get("/characters/999999/itemflow", 404)
	get("/characters/abc/itemflow", 404)
	get("/characters/999999", 404)
	get("/characters/abc", 404)
	get("/nope", 404)
	contains(get("/admin.js", 200), "dialog")
	contains(get("/api/items?q=40308", 200), "40308")
	if icon := get("/icons/7.png", 200); !strings.HasPrefix(icon, "\x89PNG") {
		t.Fatal("圖示不是 PNG")
	}
	get("/icons/8.png", 404)
	get("/icons/abc.png", 404)

	// 倉庫：新增成功、找不到角色
	add := url.Values{"item_id": {"40308"}, "count": {"10"}, "enchant": {"0"}, "bless": {"1"}, "wh": {"3"}, "password": {"e2e-admin"}}
	if loc := post(hero+"/warehouse", add); !strings.Contains(loc, "msg="+msgWarehouseAdded) {
		t.Fatalf("新增倉庫道具 loc=%s", loc)
	}
	if got := post("/characters/999999/warehouse", add); !strings.HasPrefix(got, "404") {
		t.Fatalf("不存在的角色 %s", got)
	}
	if got := post("/characters/abc/warehouse", add); !strings.HasPrefix(got, "404") {
		t.Fatalf("角色編號錯誤 %s", got)
	}

	// 能力值：密碼錯誤 → 成功改名望與食物
	app := &app{}
	current := character{ID: heroID}
	_ = db.Pool.QueryRow(t.Context(), `SELECT level, exp, lawful, karma, pk_count, str, dex, con, wis, intel, cha, max_hp, max_mp, hp, mp, food, bonus_stats, elixir_stats FROM characters WHERE id=$1`, heroID).
		Scan(&current.Level, &current.Exp, &current.Lawful, &current.Karma, &current.PKCount, &current.Str, &current.Dex, &current.Con, &current.Wis,
			&current.Intel, &current.Cha, &current.MaxHP, &current.MaxMP, &current.HP, &current.MP, &current.Food, &current.BonusStats, &current.ElixirStats)
	stats := url.Values{"password": {"wrong"}}
	for _, f := range app.newStatForm(current, nil).Fields {
		stats.Set(f.Key, f.Value)
		stats.Set("old_"+f.Key, f.Old)
	}
	if loc := post(hero+"/stats", stats); !strings.Contains(loc, "password") {
		t.Fatalf("密碼錯誤 loc=%s", loc)
	}
	stats.Set("password", "e2e-admin")
	stats.Set("level", "53")
	if loc := post(hero+"/stats", stats); !strings.Contains(loc, "ok") {
		t.Fatalf("修改能力值 loc=%s", loc)
	}
	if got := post("/characters/999999/stats", stats); !strings.HasPrefix(got, "404") {
		t.Fatalf("不存在的角色 %s", got)
	}

	// Buff：新增、移除、改時間
	buff := url.Values{"buff": {"43", "42"}, "old_buff": {"43"}, "minutes": {"30"}, "password": {"e2e-admin"}}
	if loc := post(hero+"/buffs", buff); !strings.Contains(loc, "bmsg=ok") {
		t.Fatalf("新增 buff loc=%s", loc)
	}
	buff = url.Values{"buff": {"43"}, "old_buff": {"43", "42"}, "retime": {"1"}, "minutes": {"5"}, "password": {"e2e-admin"}}
	if loc := post(hero+"/buffs", buff); !strings.Contains(loc, "bmsg=ok") {
		t.Fatalf("移除與改時間 loc=%s", loc)
	}
	var skill, remaining int
	if err := db.Pool.QueryRow(t.Context(), `SELECT skill_id, remaining_time FROM character_buffs WHERE char_id=$1`, heroID).Scan(&skill, &remaining); err != nil || skill != 43 || remaining != 300 {
		t.Fatalf("buff skill=%d remaining=%d err=%v", skill, remaining, err)
	}
	if got := post("/characters/999999/buffs", buff); !strings.HasPrefix(got, "404") {
		t.Fatalf("不存在的角色 %s", got)
	}

	// 封鎖與解除
	for _, step := range []struct{ ban, msg, page string }{{"1", "kmsg=banned", "帳號已封鎖"}, {"0", "kmsg=unbanned", "封鎖帳號"}} {
		if loc := post(hero+"/ban", url.Values{"ban": {step.ban}, "password": {"e2e-admin"}}); !strings.Contains(loc, step.msg) {
			t.Fatalf("封鎖 loc=%s", loc)
		}
		contains(get(hero+"?"+step.msg, 200), step.page)
	}

	// 角色在線上時拒絕修改
	if _, err := db.Pool.Exec(t.Context(), `UPDATE accounts SET online = TRUE`); err != nil {
		t.Fatal(err)
	}
	stats.Set("level", "54")
	if loc := post(hero+"/stats", stats); !strings.Contains(loc, "online") {
		t.Fatalf("線上角色 loc=%s", loc)
	}
	if loc := post(hero+"/buffs", url.Values{"buff": {"42"}, "minutes": {"1"}, "password": {"e2e-admin"}}); !strings.Contains(loc, "online") {
		t.Fatalf("線上角色 loc=%s", loc)
	}

	// 資料庫壞掉時回 500 而不是半頁內容
	for _, table := range []string{"character_quests", "clans"} {
		if _, err := db.Pool.Exec(t.Context(), `ALTER TABLE `+table+` RENAME TO `+table+`_gone`); err != nil {
			t.Fatal(err)
		}
	}
	get(hero, 500)
	get("/clans", 500)
	get("/", 500)
	for _, table := range []string{"character_pets", "character_buffs", "warehouse_items", "character_items", "characters"} {
		if _, err := db.Pool.Exec(t.Context(), `ALTER TABLE `+table+` RENAME TO `+table+`_gone`); err != nil {
			t.Fatal(err)
		}
		get(hero, 500)
	}
	get("/characters", 500)
	if loc := post(hero+"/warehouse", add); !strings.Contains(loc, "failed") {
		t.Fatalf("寫入失敗應回報 loc=%s", loc)
	}
	if loc := post(hero+"/buffs", buff); !strings.Contains(loc, "failed") {
		t.Fatalf("寫入失敗應回報 loc=%s", loc)
	}
	if loc := post(hero+"/stats", stats); !strings.Contains(loc, "failed") {
		t.Fatalf("寫入失敗應回報 loc=%s", loc)
	}

	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("關閉逾時")
	}
}

func waitUp(t *testing.T, client *http.Client, url string, done <-chan error) {
	t.Helper()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	deadline := time.After(30 * time.Second)
	for {
		select {
		case <-done:
			t.Fatal("伺服器啟動失敗")
		case <-deadline:
			t.Fatal("伺服器啟動逾時")
		case <-tick.C:
			if res, err := client.Get(url); err == nil {
				res.Body.Close()
				return
			}
		}
	}
}

func TestRunStartupErrors(t *testing.T) {
	quiet := slog.New(slog.DiscardHandler)
	for _, env := range []string{"L1JGO_WEB_PASSWORD", "L1JGO_WEB_ADMIN_PASSWORD", "L1JGO_WEB_ADDR", "L1JGO_GAME_DIR", "L1JGO_CLIENT_DIR", "L1JGO_ICONS_DIR"} {
		t.Setenv(env, "")
	}
	t.Setenv("L1JGO_CONFIG", writeGameConfig(t, "0.0.0.0:7001"))
	t.Setenv("L1JGO_WEB_DSN", "postgres://nobody:x@127.0.0.1:1/none?connect_timeout=1")

	empty := t.TempDir()
	run := func(args ...string) error { return Run(t.Context(), quiet, args) }
	for name, err := range map[string]error{
		"未知參數":      run("-nope"),
		"非本機位址未設密碼": run("-addr", "0.0.0.0:8080"),
		"沒有遊戲資料":    run("-game-dir", empty),
		"資料庫連不上":    run("-game-dir", "../.."),
		"匯出缺客戶端目錄":  run("-export-icons"),
		"客戶端目錄沒有圖示": run("-export-icons", "-client-dir", empty),
		"圖示目錄不可寫入":  run("-export-icons", "-client-dir", fakeClient(t), "-icons-dir", filepath.Join(writeGameConfig(t, ""), "x")),
	} {
		if err == nil {
			t.Errorf("%s 應回報錯誤", name)
		}
	}
	out := filepath.Join(t.TempDir(), "icons")
	if err := run("-export-icons", "-game-dir", "../..", "-client-dir", fakeClient(t), "-icons-dir", out); err != nil {
		t.Fatal(err)
	}
	if icons, err := openIcons(quiet, config{IconsDir: out}); err != nil || !icons.has(7) || icons.has(8) || len(icons.spells()) != 0 {
		t.Fatalf("匯出的圖示 err=%v", err)
	}
	if icons, err := openIcons(quiet, config{IconsDir: empty}); err != nil || icons.has(7) || icons.spells() != nil {
		t.Fatalf("沒有圖示來源 err=%v", err)
	}
	if _, err := openIcons(quiet, config{IconsDir: empty, ClientDir: empty}); err == nil {
		t.Fatal("客戶端目錄沒有索引應回報錯誤")
	}

	// DSN 缺漏、設定檔缺漏
	t.Setenv("L1JGO_WEB_DSN", "")
	if err := run("-game-dir", "../.."); err == nil {
		t.Error("沒有 DSN 應回報錯誤")
	}
	t.Setenv("L1JGO_CONFIG", "")
	if err := run("-game-dir", empty); err == nil {
		t.Error("沒有設定檔應回報錯誤")
	}
	if got := gameConfigPath(empty, ""); got != filepath.Join(empty, "config", "server.toml") {
		t.Errorf("path=%s", got)
	}
	local := filepath.Join(empty, "config", "server.local.toml")
	if err := os.MkdirAll(filepath.Dir(local), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := gameConfigPath(empty, ""); got != local {
		t.Errorf("應優先使用 server.local.toml，path=%s", got)
	}

	// 位址已被占用
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	if err := serve(t.Context(), &http.Server{Addr: busy.Addr().String(), ReadHeaderTimeout: time.Second}); err == nil {
		t.Error("占用的位址應回報錯誤")
	}
}

// syncBuffer 讓測試可以在失敗時看到伺服器日誌，伺服器 goroutine 與測試 goroutine 同時存取。
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
