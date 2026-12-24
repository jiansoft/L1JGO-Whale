package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"

	"github.com/l1jgo/server/internal/charcalc"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 陪玩模式 — 機器人像玩家一樣在伺服器裡活動，聽主人的話
// ============================================================

const (
	// maxCompanions 不超過伺服器預設的同一 IP 連線上限（20），並留幾條給玩家自己。
	maxCompanions = 15

	passwordEnv = "TESTBOT_PASSWORD"

	reconnectMin = 10 * time.Second
	reconnectMax = 2 * time.Minute
)

// errRefused 代表再試也不會成功（密碼錯誤、名稱不能用），不再重新連線。
var errRefused = errors.New("伺服器拒絕")

// companionConfig 是陪玩模式的設定。
type companionConfig struct {
	addr     string
	owner    string // 主人的角色名稱；只聽這個角色的命令、只接受他的組隊與交易
	password string
	names    []string // 角色名稱；帳號已經有角色時沿用原本的
	prefix   string   // 帳號名稱的開頭，後面接 01、02…
	bots     int
	duration time.Duration // 0 = 一直到按下 Ctrl+C
}

func (c companionConfig) validate(addrGiven bool) error {
	switch {
	case !addrGiven:
		return errors.New("陪玩模式會建立帳號與角色，必須用 -addr 指定伺服器")
	case c.owner == "":
		return errors.New("必須用 -owner 指定你的角色名稱")
	case c.password == "":
		return fmt.Errorf("必須用環境變數 %s 或 -password 指定機器人帳號的密碼", passwordEnv)
	case c.bots > maxCompanions:
		return fmt.Errorf("-play 最多 %d 個，同一 IP 的連線數有上限", maxCompanions)
	case c.duration < 0:
		return errors.New("-duration 不能小於 0")
	}
	return nil
}

// newCompanionConfig 由命令列參數組出設定。密碼不使用內建的預設值，免得帳號被人猜到。
func newCompanionConfig(addr, owner, password, names string, bots int, duration time.Duration) companionConfig {
	cfg := companionConfig{addr: addr, owner: owner, password: os.Getenv(passwordEnv), prefix: "buddy", bots: bots}
	if flagGiven("password") {
		cfg.password = password
	}
	if flagGiven("prefix") {
		cfg.prefix = flag.Lookup("prefix").Value.String()
	}
	if flagGiven("duration") {
		cfg.duration = duration
	}
	for name := range strings.SplitSeq(names, ",") {
		if name = strings.TrimSpace(name); name != "" {
			cfg.names = append(cfg.names, name)
		}
	}
	return cfg
}

var defaultNames = []string{
	"小麥茶", "阿橘", "夜貓子", "布丁狗狗", "風鈴草", "老王賣瓜", "月光餅", "鐵板燒",
	"青木瓜", "雪花冰", "不想上班", "米血糕", "北極星星", "打瞌睡", "芋頭酥",
}

// companionClasses 依序分配給每個機器人：騎士、法師、妖精、王族、黑暗妖精、龍騎士、幻術師。
var companionClasses = []int{1, 3, 2, 0, 4, 5, 6}

func (c companionConfig) name(i int) string {
	if i < len(c.names) {
		return c.names[i]
	}
	return defaultNames[i%len(defaultNames)]
}

// crew 是同一批機器人共用的東西。
type crew struct {
	cfg     companionConfig
	maps    *data.MapDataTable
	sprites *data.SprTable
	book    *handbook

	mu      sync.Mutex
	members map[string]*companion // 角色名稱 → 機器人
	claims  map[string]claim
}

type claim struct {
	count int
	until time.Time
}

func (c *crew) join(b *companion) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.members[b.charName] = b
}

func (c *crew) leave(b *companion) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.members[b.charName] == b {
		delete(c.members, b.charName)
	}
}

func (c *crew) member(name string) *companion {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.members[name]
}

// addressed 找出這句話點名了哪個機器人，沒有點名時回傳空字串。
func (c *crew) addressed(text string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	best := ""
	for name := range c.members {
		if strings.Contains(text, name) && len(name) > len(best) {
			best = name
		}
	}
	return best
}

// claim 讓同一件事最多 limit 個機器人回應，避免大家同時說一樣的話。
func (c *crew) claim(key string, limit int, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, old := range c.claims {
		if now.After(old.until) {
			delete(c.claims, k)
		}
	}
	got := c.claims[key]
	if got.count >= limit {
		return false
	}
	c.claims[key] = claim{got.count + 1, now.Add(5 * time.Second)}
	return true
}

// runCompanions 讓機器人陸續上線，直到按下 Ctrl+C 或時間到。
func runCompanions(cfg companionConfig) error {
	fmt.Println("載入地圖與動作資料…")
	maps, err := data.LoadMapData("data/yaml/map_list.yaml", "map")
	if err != nil {
		return fmt.Errorf("載入地圖（請在專案根目錄執行）: %w", err)
	}
	if maps.Count() == 0 {
		return errors.New("找不到地圖檔，請在專案根目錄執行")
	}
	sprites, err := data.LoadSprTable("data/yaml/spr_action.yaml")
	if err != nil {
		return fmt.Errorf("載入動作資料: %w", err)
	}
	book, err := loadHandbook()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if cfg.duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.duration)
		defer cancel()
	}

	fmt.Printf("陪玩模式：%d 個機器人連到 %s，主人是 %s。按 Ctrl+C 讓他們下線。\n", cfg.bots, cfg.addr, cfg.owner)
	team := &crew{cfg: cfg, maps: maps, sprites: sprites, book: book, members: map[string]*companion{}, claims: map[string]claim{}}
	var running sync.WaitGroup
	var refused sync.Map
	for i := range cfg.bots {
		running.Go(func() {
			if !sleep(ctx, time.Duration(i)*3*time.Second) { // 陸續上線
				return
			}
			if err := team.keepOnline(ctx, i); err != nil {
				refused.Store(i, err)
			}
		})
	}
	running.Wait()
	failed := 0
	refused.Range(func(_, _ any) bool { failed++; return true })
	if failed > 0 {
		return fmt.Errorf("有 %d 個機器人無法登入", failed)
	}
	fmt.Println("機器人都下線了")
	return nil
}

// sleep 等待 d；ctx 先結束時回傳 false。
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// keepOnline 讓第 i 個機器人保持在線，斷線就重新連線；伺服器明確拒絕時才放棄。
func (c *crew) keepOnline(ctx context.Context, i int) error {
	account := fmt.Sprintf("%s%02d", c.cfg.prefix, i+1)
	wait := reconnectMin
	for ctx.Err() == nil {
		start := time.Now()
		err := c.session(ctx, account, i)
		if ctx.Err() != nil {
			return nil
		}
		fmt.Printf("[%s] 離線：%v\n", account, err)
		if errors.Is(err, errRefused) {
			return err
		}
		if time.Since(start) > reconnectMax {
			wait = reconnectMin
		}
		sleep(ctx, wait)
		wait = min(wait*2, reconnectMax)
	}
	return nil
}

// session 登入一次，直到斷線或 ctx 結束。
func (c *crew) session(ctx context.Context, account string, i int) error {
	tc, err := dialServer(c.cfg.addr, account)
	if err != nil {
		return err
	}
	defer tc.close()
	b := newCompanion(tc, c, companionClasses[i%len(companionClasses)])
	if err := b.enter(account, c.cfg.password, c.cfg.name(i), byte(i%2)); err != nil {
		return err
	}
	c.join(b)
	defer c.leave(b)
	fmt.Printf("[%s] %s 上線\n", account, b.charName)

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	received := make(chan struct{})
	go func() {
		defer close(received)
		cancel(tc.receiveAll(b.observe))
	}()
	b.live(ctx)
	tc.close() // 伺服器發現斷線就會存檔
	<-received
	return context.Cause(ctx)
}

// enter 登入並進入世界，帳號沒有角色就建立一個。
func (b *companion) enter(account, password, name string, sex byte) error {
	if err := b.TestConnection(); err != nil {
		return fmt.Errorf("握手: %w", err)
	}
	if err := b.TestLogin(account, password); err != nil {
		if errors.Is(err, errWrongPassword) {
			return fmt.Errorf("%w：帳號 %s 的密碼不對，或伺服器沒有開放自動建立帳號", errRefused, account)
		}
		return fmt.Errorf("登入: %w", err)
	}
	err := b.TestCharList()
	if errors.Is(err, errNoCharacter) {
		err = b.createCompanion(name, sex)
	}
	if err != nil {
		return fmt.Errorf("角色: %w", err)
	}
	b.charName = b.charNames[0]
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_ENTER_WORLD)
	w.WriteS(b.charName)
	return b.sendPacket(w)
}

// createCompanion 建立角色；名稱被用走時在後面加數字。
func (b *companion) createCompanion(name string, sex byte) error {
	const nameExists = 6
	try := name
	for n := 2; ; n++ {
		reason, err := b.createCharacter(try, byte(b.class), sex, companionStats(b.class))
		if err != nil {
			return err
		}
		if reason == charCreated {
			return nil
		}
		if reason != nameExists || n > 9 {
			return fmt.Errorf("%w：不能建立角色 %s（代碼 %d）", errRefused, try, reason)
		}
		try = fmt.Sprintf("%s%d", name, n)
	}
}

// companionStats 分配自由點數：一半給主要能力，其餘給體質。順序是力、敏、體、精、魅、智。
func companionStats(class int) [6]byte {
	d := cmp.Or(charcalc.CreateData(class), charcalc.CreateData(1))
	stats := [6]int{d.BaseSTR, d.BaseDEX, d.BaseCON, d.BaseWIS, d.BaseCHA, d.BaseINT}
	const strength, con, intel = 0, 2, 5
	main := strength
	if class == classWizard || class == classIllusionist {
		main = intel
	}
	stats[main] += d.BonusAmount - d.BonusAmount/2
	stats[con] += d.BonusAmount / 2
	var out [6]byte
	for i, v := range stats {
		out[i] = byte(v)
	}
	return out
}

const (
	classWizard      = 3
	classIllusionist = 6
)

// jitter 讓間隔前後差一點，動作才不會整齊得不自然。
func jitter(d time.Duration) time.Duration {
	return d + rand.N(d/5+1)
}
