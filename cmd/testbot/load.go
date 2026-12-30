package main

import (
	"bufio"
	"cmp"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 壓力測試 — 多個機器人同時上線，走動、打怪、說話
// ============================================================

const (
	// firstNpcID 以上是怪物、NPC 與寵物，以下是玩家。
	firstNpcID = 200_000_000

	// loginParallel 是同時登入的機器人數；伺服器驗證密碼要數十毫秒，太多會互相等到逾時。
	loginParallel = 4

	reportInterval = 10 * time.Second
)

// 朝向 0～7 對應的座標變化。
var (
	stepX = [8]int32{0, 1, 1, 1, 0, -1, -1, -1}
	stepY = [8]int32{-1, -1, 0, 1, 1, 1, 0, -1}
)

// loadConfig 是壓力測試的設定。
type loadConfig struct {
	addr     string
	prefix   string // 帳號與角色名稱的開頭，後面接 0001、0002…
	password string
	bots     int
	duration time.Duration // 全部上線後持續多久
	move     time.Duration // 每一步的間隔
	attack   time.Duration // 每一次攻擊的間隔；太短會被伺服器的攻擊頻率檢查擋下
	chat     time.Duration // 說話的間隔；用自己那句話回來的時間量延遲
}

func (c loadConfig) validate(addrGiven bool) error {
	switch {
	case !addrGiven:
		return errors.New("壓力測試會建立帳號與角色，必須用 -addr 指定測試用的伺服器")
	case c.bots > 9999:
		return errors.New("-load 最多 9999")
	case c.move <= 0 || c.attack <= 0 || c.chat <= 0 || c.duration <= 0:
		return errors.New("-move、-attack、-chat、-duration 必須大於 0")
	}
	return nil
}

// flagGiven 回報命令列是否有指定這個參數。
func flagGiven(name string) bool {
	given := false
	flag.Visit(func(f *flag.Flag) { given = given || f.Name == name })
	return given
}

// loadStats 是所有機器人共用的統計。
type loadStats struct {
	online, lost, deaths   atomic.Int64
	packetsIn, bytesIn     atomic.Int64
	steps, attacks, spoken atomic.Int64

	mu      sync.Mutex
	latency []time.Duration
}

func (s *loadStats) addLatency(d time.Duration) {
	s.mu.Lock()
	s.latency = append(s.latency, d)
	s.mu.Unlock()
}

// takeLatency 取出並清空目前累積的延遲。
func (s *loadStats) takeLatency() []time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	samples := s.latency
	s.latency = nil
	return samples
}

// latencySummary 整理延遲的中位數、第 95 與 99 百分位和最大值；會排序 samples。
func latencySummary(samples []time.Duration) string {
	if len(samples) == 0 {
		return "沒有樣本"
	}
	slices.Sort(samples)
	at := func(percent int) time.Duration {
		return samples[(len(samples)-1)*percent/100].Round(100 * time.Microsecond)
	}
	return fmt.Sprintf("p50=%v p95=%v p99=%v 最大=%v（%d 筆）", at(50), at(95), at(99), at(100), len(samples))
}

type point struct{ x, y int32 }

func (p point) step(heading byte) point {
	return point{p.x + stepX[heading], p.y + stepY[heading]}
}

func (p point) distance(q point) int32 {
	return max(p.x-q.x, q.x-p.x, p.y-q.y, q.y-p.y)
}

// headingTo 回傳從 p 走向 q 的朝向；兩點相同時回傳 0。
func (p point) headingTo(q point) byte {
	dx, dy := int32(cmp.Compare(q.x, p.x)), int32(cmp.Compare(q.y, p.y))
	for h := range byte(8) {
		if stepX[h] == dx && stepY[h] == dy {
			return h
		}
	}
	return 0
}

// loadBot 是壓力測試的一個機器人：一個 goroutine 收封包更新周圍狀況，另一個決定動作。
type loadBot struct {
	*TestClient
	stats *loadStats

	mu       sync.Mutex
	entered  bool            // 收到自己的外觀後才開始動作
	self     point           // 自己的座標
	selfID   int32           // 自己的角色編號
	others   map[int32]point // 畫面內的玩家、怪物與 NPC
	dead     bool
	spokenAt time.Time // 上一句話送出的時間；零值代表沒有在等

	nextAttack time.Time // 下一次可以攻擊的時間；只有 act 會用到
}

// loginBot 登入並進入世界，沒有角色就先建立一個。
func loginBot(cfg loadConfig, stats *loadStats, name string) (*loadBot, error) {
	tc, err := dialServer(cfg.addr, name)
	if err != nil {
		return nil, err
	}
	b := &loadBot{TestClient: tc, stats: stats, others: make(map[int32]point)}
	if err := b.enter(name, cfg.password); err != nil {
		tc.close()
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return b, nil
}

func (b *loadBot) enter(name, password string) error {
	if err := b.TestConnection(); err != nil {
		return fmt.Errorf("握手: %w", err)
	}
	if err := b.TestLogin(name, password); err != nil {
		return fmt.Errorf("登入: %w", err)
	}
	err := b.TestCharList()
	if errors.Is(err, errNoCharacter) {
		err = b.createKnight(name)
	}
	if err != nil {
		return fmt.Errorf("角色: %w", err)
	}
	b.charName = b.charNames[0]
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_ENTER_WORLD)
	w.WriteS(b.charName)
	return b.sendPacket(w)
}

// charCreated 是建立角色成功的代碼。
const charCreated = 2

// createCharacter 建立角色，回傳伺服器的結果代碼。能力順序是力、敏、體、精、魅、智。
func (tc *TestClient) createCharacter(name string, class, sex byte, stats [6]byte) (reason byte, err error) {
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_CREATE_CUSTOM_CHARACTER)
	w.WriteS(name)
	w.WriteC(class)
	w.WriteC(sex)
	w.WriteBytes(stats[:])
	if err := tc.sendPacket(w); err != nil {
		return 0, err
	}
	reply, err := tc.readPacketExpect(10*time.Second, packet.S_OPCODE_CREATE_CHARACTER_CHECK)
	if err != nil {
		return 0, err
	}
	if reason := reply.NewReader().ReadC(); reason != charCreated {
		return reason, nil
	}
	if _, err := tc.readPacketExpect(5*time.Second, packet.S_OPCODE_NEW_CHAR_INFO); err != nil {
		return 0, err
	}
	tc.charNames = []string{name}
	return charCreated, nil
}

// createKnight 建立一個騎士，自由點數全部加在力量。
func (b *loadBot) createKnight(name string) error {
	reason, err := b.createCharacter(name, 1, 0, [6]byte{20, 12, 14, 9, 12, 8})
	if err == nil && reason != charCreated {
		err = fmt.Errorf("建立角色失敗: reason=%d", reason)
	}
	return err
}

// receive 持續收封包直到斷線。
func (b *loadBot) receive() error {
	const header = 2
	return b.receiveAll(func(data []byte) {
		b.stats.packetsIn.Add(1)
		b.stats.bytesIn.Add(int64(len(data) + header))
		b.observe(data)
	})
}

// receiveAll 把收到的每個封包解密後交給 handle，直到斷線。data 只在 handle 執行期間有效。
func (tc *TestClient) receiveAll(handle func(data []byte)) error {
	if err := tc.conn.SetReadDeadline(time.Time{}); err != nil {
		return err
	}
	in := bufio.NewReaderSize(tc.conn, 8<<10) // 上萬條連線各有一個；大的封包 io.ReadFull 會直接讀進 buf
	var header [2]byte
	var buf []byte
	for {
		if _, err := io.ReadFull(in, header[:]); err != nil {
			return err
		}
		size := int(binary.LittleEndian.Uint16(header[:])) - len(header)
		if size < 1 {
			return fmt.Errorf("框架長度無效: %d", size)
		}
		buf = slices.Grow(buf[:0], size)[:size]
		if _, err := io.ReadFull(in, buf); err != nil {
			return err
		}
		tc.cipher.Decrypt(buf)
		handle(buf)
	}
}

// observe 依收到的封包更新自己與周圍物件的狀況。
func (b *loadBot) observe(data []byte) {
	r := packet.NewReader(data)
	b.mu.Lock()
	defer b.mu.Unlock()
	switch data[0] {
	case packet.S_OPCODE_WORLD: // 換地圖，原本看到的都不在了
		clear(b.others)
	case packet.S_OPCODE_PUT_OBJECT:
		b.observeObject(r)
	case packet.S_OPCODE_MOVE_OBJECT: // 座標是移動前的位置
		id := r.ReadD()
		from := point{int32(r.ReadH()), int32(r.ReadH())}
		if heading := r.ReadC(); heading < 8 && id != b.selfID {
			b.others[id] = from.step(heading)
		}
	case packet.S_OPCODE_REMOVE_OBJECT:
		delete(b.others, r.ReadD())
	case packet.S_OPCODE_HIT_POINT:
		if hp := r.ReadD(); hp <= 0 && !b.dead {
			b.dead = true
			b.stats.deaths.Add(1)
		} else if hp > 0 {
			b.dead = false
		}
	case packet.S_OPCODE_SAY:
		_ = r.ReadC() // 頻道
		if r.ReadD() == b.selfID && !b.spokenAt.IsZero() {
			b.stats.addLatency(time.Since(b.spokenAt))
			b.spokenAt = time.Time{}
		}
	}
}

func (b *loadBot) observeObject(r *packet.Reader) {
	at := point{int32(r.ReadH()), int32(r.ReadH())}
	id := r.ReadD()
	if id >= firstNpcID {
		b.others[id] = at
		return
	}
	_ = r.ReadH() // 外觀
	for range 4 { // 武器、朝向、亮度、速度
		_ = r.ReadC()
	}
	_ = r.ReadD()
	_ = r.ReadH() // 正義值
	if r.ReadS() != b.charName {
		b.others[id] = at
		return
	}
	b.self, b.selfID, b.entered = at, id, true
}

// act 依間隔走動、攻擊與說話，直到 stop 關閉或送不出去。
func (b *loadBot) act(cfg loadConfig, stop <-chan struct{}) {
	// 錯開每個機器人的節奏，避免所有封包擠在同一瞬間
	time.Sleep(rand.N(cfg.move))
	moves := time.NewTicker(cfg.move)
	defer moves.Stop()
	nextChat := time.Now().Add(rand.N(cfg.chat))
	heading := byte(rand.IntN(8))
	for {
		select {
		case <-stop:
			return
		case <-moves.C:
		}
		if now := time.Now(); now.After(nextChat) && b.speak(now) {
			nextChat = now.Add(cfg.chat)
		}
		var err error
		if heading, err = b.moveOrAttack(cfg, heading); err != nil {
			return
		}
	}
}

// speak 說一句話並記下時間；還沒進入世界或上一句還沒回來時不說。
func (b *loadBot) speak(now time.Time) bool {
	b.mu.Lock()
	ready := b.entered && b.spokenAt.IsZero()
	if ready {
		b.spokenAt = now
	}
	b.mu.Unlock()
	if !ready {
		return false
	}
	b.stats.spoken.Add(1)
	return b.sendChat("壓力測試") == nil
}

// moveOrAttack 攻擊身邊的怪物，沒有就走向最近的怪物，都沒有就沿著目前方向閒逛。回傳新的朝向。
func (b *loadBot) moveOrAttack(cfg loadConfig, heading byte) (byte, error) {
	b.mu.Lock()
	if !b.entered {
		b.mu.Unlock()
		return heading, nil
	}
	if b.dead {
		b.mu.Unlock()
		return heading, b.sendPacket(packet.NewWriterWithOpcode(packet.C_OPCODE_RESTART))
	}
	target, at, found := b.nearestNpc()
	if found && b.self.distance(at) <= 1 {
		b.mu.Unlock()
		now := time.Now()
		if now.Before(b.nextAttack) {
			return heading, nil
		}
		b.nextAttack = now.Add(cfg.attack)
		b.stats.attacks.Add(1)
		return heading, b.sendAttack(target)
	}
	if found {
		heading = b.self.headingTo(at)
	} else if rand.IntN(8) == 0 {
		heading = byte(rand.IntN(8))
	}
	heading, free := b.freeHeading(heading)
	if free {
		b.self = b.self.step(heading)
	}
	b.mu.Unlock()
	if !free {
		return heading, nil
	}
	b.stats.steps.Add(1)
	return heading, b.sendMove(heading)
}

// nearestNpc 找最近的怪物或 NPC；呼叫端要持有 mu。
func (b *loadBot) nearestNpc() (id int32, at point, found bool) {
	best := int32(0)
	for otherID, p := range b.others {
		if otherID < firstNpcID {
			continue
		}
		if d := b.self.distance(p); !found || d < best {
			id, at, best, found = otherID, p, d, true
		}
	}
	return id, at, found
}

// freeHeading 從 heading 開始找一個沒有被佔住的方向（真的客戶端也不會走進別人站的格子）。呼叫端要持有 mu。
func (b *loadBot) freeHeading(heading byte) (byte, bool) {
	taken := make(map[point]bool, 8)
	for _, p := range b.others {
		if b.self.distance(p) <= 1 {
			taken[p] = true
		}
	}
	for turn := range byte(8) {
		if h := (heading + turn) % 8; !taken[b.self.step(h)] {
			return h, true
		}
	}
	return heading, false
}

// runLoad 讓所有機器人上線，持續 cfg.duration 後輸出統計。
func runLoad(cfg loadConfig) error {
	stats := &loadStats{}
	stop := make(chan struct{})
	var running, logins sync.WaitGroup
	slots := make(chan struct{}, loginParallel)
	var failed atomic.Int64

	fmt.Printf("壓力測試：%d 個機器人連到 %s\n", cfg.bots, cfg.addr)
	start := time.Now()
	for i := range cfg.bots {
		slots <- struct{}{}
		logins.Go(func() {
			defer func() { <-slots }()
			b, err := loginBot(cfg, stats, fmt.Sprintf("%s%04d", cfg.prefix, i+1))
			if err != nil {
				failed.Add(1)
				fmt.Println("登入失敗:", err)
				return
			}
			stats.online.Add(1)
			running.Go(func() { b.act(cfg, stop) })
			running.Go(func() {
				err := b.receive()
				select {
				case <-stop:
				default:
					stats.lost.Add(1)
					fmt.Printf("%s 斷線: %v\n", b.label, err)
				}
				stats.online.Add(-1)
			})
			running.Go(func() {
				<-stop
				b.close()
			})
		})
	}
	logins.Wait()
	fmt.Printf("%d 個上線、%d 個失敗，花了 %v\n", stats.online.Load(), failed.Load(), time.Since(start).Round(time.Millisecond))
	fmt.Println("上線期間的延遲:", latencySummary(stats.takeLatency()))

	all := stats.report(cfg.duration)
	close(stop)
	running.Wait()

	fmt.Printf("\n結束：斷線 %d、死亡 %d、走路 %d 步、攻擊 %d 次、說話 %d 句\n",
		stats.lost.Load(), stats.deaths.Load(), stats.steps.Load(), stats.attacks.Load(), stats.spoken.Load())
	fmt.Println("延遲:", latencySummary(all))
	if failed.Load() > 0 || stats.lost.Load() > 0 {
		return fmt.Errorf("有 %d 個登入失敗、%d 個中途斷線", failed.Load(), stats.lost.Load())
	}
	return nil
}

// report 每隔一段時間輸出目前的流量與延遲，持續 duration 後回傳全部的延遲樣本。
func (s *loadStats) report(duration time.Duration) []time.Duration {
	var all []time.Duration
	end := time.Now().Add(duration)
	lastAt, lastPackets, lastBytes := time.Now(), s.packetsIn.Load(), s.bytesIn.Load()
	for {
		wait := min(time.Until(end), reportInterval)
		if wait <= 0 {
			return all
		}
		time.Sleep(wait)
		packets, bytes, samples := s.packetsIn.Load(), s.bytesIn.Load(), s.takeLatency()
		seconds := time.Since(lastAt).Seconds()
		fmt.Printf("線上 %d｜收 %.0f 封包/秒、%.1f MB/秒｜延遲 %s\n", s.online.Load(),
			float64(packets-lastPackets)/seconds, float64(bytes-lastBytes)/seconds/(1<<20), latencySummary(samples))
		all = append(all, samples...)
		lastAt, lastPackets, lastBytes = time.Now(), packets, bytes
	}
}
