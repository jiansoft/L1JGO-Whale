package main

import (
	"fmt"
	"math"
	"os"
	"runtime/debug"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"go.uber.org/zap"
)

// inputPollInterval 是兩個系統 tick 之間處理玩家封包的間隔。
const inputPollInterval = 2 * time.Millisecond

// paceEvery 是每隔多久把主迴圈的快慢寫進日誌。
const paceEvery = 5 * time.Minute

// paceTop 是日誌裡列出最花時間的幾個系統、幾種封包。
const paceTop = 6

// slowTick 是一圈花多久就寫進日誌；平均約 20 毫秒，超過這麼多玩家可能感覺得到。
const slowTick = 100 * time.Millisecond

// slowFields 是超時那一圈要寫進日誌的內容。lastGC 是上次記憶體回收結束的時間，用來判斷是不是剛好碰到。
func slowFields(t coresys.SlowTick, lastGC, now time.Time) []zap.Field {
	var top []string
	for _, c := range t.Costs[:min(len(t.Costs), paceTop)] {
		top = append(top, fmt.Sprintf("%s %.1f", c.Name, ms(c.Spent)))
	}
	return []zap.Field{zap.Float64("total_ms", ms(t.Total)), zap.Strings("top", top), zap.Float64("since_gc_ms", ms(now.Sub(lastGC)))}
}

// pace 是一段時間內系統 tick 的快慢；平均接近 tickRate 就是快要撐不住了。
type pace struct {
	since        time.Time
	ticks        int
	total, worst time.Duration
}

// ms 是毫秒數，留一位小數。
func ms(d time.Duration) float64 { return math.Round(d.Seconds()*1e4) / 10 }

// add 加上一次 tick 花的時間；滿 paceEvery 時回傳要寫進日誌的內容並重新開始算。
// costs、packets 回傳這段時間各系統與各種封包花的時間。
func (p *pace) add(spent time.Duration, now time.Time, costs, packets func() []coresys.Cost) []zap.Field {
	if p.since.IsZero() {
		p.since = now
	}
	p.ticks, p.total, p.worst = p.ticks+1, p.total+spent, max(p.worst, spent)
	if now.Sub(p.since) < paceEvery {
		return nil
	}
	var busy time.Duration // 包含兩圈之間處理玩家封包的時間
	systems := costs()
	for _, c := range systems {
		busy += c.Spent
	}
	top := func(costs []coresys.Cost) (list []string) { // 平均每圈花幾毫秒
		for _, c := range costs[:min(len(costs), paceTop)] {
			list = append(list, fmt.Sprintf("%s %.1f", c.Name, ms(c.Spent/time.Duration(p.ticks))))
		}
		return list
	}
	fields := []zap.Field{
		zap.Float64("average_ms", ms(p.total/time.Duration(p.ticks))), zap.Float64("worst_ms", ms(p.worst)), zap.Int("ticks", p.ticks),
		zap.Int("busy_percent", int(100*busy/now.Sub(p.since))), zap.Strings("top", top(systems)), zap.Strings("packets", top(packets())),
	}
	*p = pace{since: now}
	return fields
}

// panicError 是遊戲邏輯的 panic；stack 只寫進日誌，不印在視窗上。
type panicError struct {
	value any
	stack []byte
}

func (e *panicError) Error() string { return fmt.Sprintf("遊戲邏輯異常: %v", e.value) }

// protect 執行 fn，把 panic 轉成錯誤，讓呼叫端有機會先替玩家存檔。
func protect(fn func()) (err error) {
	defer func() {
		if value := recover(); value != nil {
			err = &panicError{value: value, stack: debug.Stack()}
		}
	}()
	fn()
	return nil
}

// gameLoop 是遊戲主迴圈：系統 tick 執行全部階段，中間高頻處理玩家輸入。
type gameLoop struct {
	runner   *coresys.Runner
	tickRate time.Duration
	signals  <-chan os.Signal
	shutdown <-chan struct{}       // GM 的關機倒數結束
	goodbye  func()                // 關閉前通知玩家
	save     func()                // 替所有線上玩家存檔
	online   func() int            // 線上人數，寫日誌用
	kills    func() int            // 上次寫日誌到現在打倒了幾隻怪物
	packets  func() []coresys.Cost // 各種封包花的時間，寫日誌用
	log      *zap.Logger
}

// run 執行到收到關閉通知（回傳 nil）或遊戲邏輯異常（回傳錯誤）為止，結束前都會替玩家存檔。
// 異常後不繼續執行：出錯的邏輯可能只做了一半，留在記憶體裡的狀態不可靠。
func (l gameLoop) run() error {
	systemTicker := time.NewTicker(l.tickRate)
	defer systemTicker.Stop()
	inputPoll := time.NewTicker(inputPollInterval)
	defer inputPoll.Stop()

	var err error
	var speed pace
	for running := true; running && err == nil; {
		select {
		case <-systemTicker.C:
			// Phase 0 可能是空操作，因 inputPoll 已排空
			begin := time.Now()
			err = protect(func() { l.runner.Tick(l.tickRate) })
			if fields := speed.add(time.Since(begin), time.Now(), l.runner.TakeCosts, l.packets); fields != nil {
				l.log.Info("遊戲主迴圈每圈花的時間", append(fields, zap.Int("players", l.online()), zap.Int("kills", l.kills()))...)
			}
		case <-inputPoll.C:
			err = protect(func() { l.runner.TickPhase(coresys.PhaseInput, 0) })
		case sig := <-l.signals:
			l.log.Info("收到關閉信號", zap.String("signal", sig.String()))
			running = false
		case <-l.shutdown:
			l.log.Info("關機倒數結束")
			running = false
		}
	}
	if err != nil {
		l.logPanic("遊戲邏輯異常，替所有玩家存檔後停止伺服器", err)
	}
	// 通知玩家只是送進佇列，不會等待網路，所以放在存檔前面；存檔期間剛好讓訊息送出去
	for _, step := range []func(){l.goodbye, l.save} {
		if stepErr := protect(step); stepErr != nil {
			l.logPanic("關閉伺服器時發生異常", stepErr)
		}
	}
	return err
}

func (l gameLoop) logPanic(msg string, err error) {
	fields := []zap.Field{zap.Error(err)}
	if p, ok := err.(*panicError); ok {
		fields = append(fields, zap.ByteString("stack", p.stack))
	}
	l.log.Error(msg, fields...)
}
