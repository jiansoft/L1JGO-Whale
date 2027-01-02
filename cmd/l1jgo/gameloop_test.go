package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

type fakeSystem struct {
	phase  coresys.Phase
	update func()
}

func broken(chan<- os.Signal, chan<- struct{}) { panic("壞掉了") }

func (f fakeSystem) Phase() coresys.Phase   { return f.phase }
func (f fakeSystem) Update(_ time.Duration) { f.update() }

// 不論怎麼結束都要先替玩家存檔；只有遊戲邏輯異常時回傳錯誤。
func TestGameLoopAlwaysSaves(t *testing.T) {
	const tick = 200 * time.Millisecond
	for _, tt := range []struct {
		name      string
		phase     coresys.Phase
		update    func(signals chan<- os.Signal, countdown chan<- struct{})
		saveFails bool
		wantErr   bool
	}{
		{name: "收到關閉信號", update: func(signals chan<- os.Signal, _ chan<- struct{}) { signals <- os.Interrupt }},
		{name: "關機倒數結束", update: func(_ chan<- os.Signal, countdown chan<- struct{}) { countdown <- struct{}{} }},
		{name: "怪物 AI 異常", phase: coresys.PhaseUpdate, update: broken, wantErr: true},
		{name: "輸入階段異常", phase: coresys.PhaseInput, update: broken, wantErr: true},
		{name: "存檔也異常", phase: coresys.PhaseUpdate, update: broken, saveFails: true, wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				core, logs := observer.New(zapcore.ErrorLevel)
				signals, countdown := make(chan os.Signal, 1), make(chan struct{}, 1) // 要在 synctest 裡建立，假時鐘才會前進
				runner := coresys.NewRunner()
				fired := false
				runner.Register(fakeSystem{tt.phase, func() {
					if !fired {
						fired = true
						tt.update(signals, countdown)
					}
				}})
				var steps []string
				err := gameLoop{
					runner: runner, tickRate: tick, signals: signals, shutdown: countdown, log: zap.New(core),
					goodbye: func() { steps = append(steps, "通知") },
					save: func() {
						steps = append(steps, "存檔")
						if tt.saveFails {
							panic("存檔壞掉了")
						}
					},
				}.run()
				if (err != nil) != tt.wantErr || !slices.Equal(steps, []string{"通知", "存檔"}) {
					t.Fatalf("err=%v 步驟=%v", err, steps)
				}
				if !tt.wantErr {
					return
				}
				first := logs.All()[0].ContextMap()
				if stack, _ := first["stack"].(string); !strings.Contains(stack, "gameloop_test.go") || strings.Contains(err.Error(), "goroutine") {
					t.Fatalf("呼叫堆疊應寫進日誌、不放在錯誤訊息：%v", err)
				}
				if want := 1; tt.saveFails && logs.Len() != want+1 || !tt.saveFails && logs.Len() != want {
					t.Fatalf("日誌 %d 筆", logs.Len())
				}
			})
		})
	}
}

// 超時的那一圈要寫下最花時間的幾個系統，和上次記憶體回收是多久以前。
func TestSlowFields(t *testing.T) {
	got := zapcore.NewMapObjectEncoder()
	now := time.Unix(1000, 0)
	slow := coresys.SlowTick{Total: 150 * time.Millisecond}
	for i := range paceTop + 1 {
		slow.Costs = append(slow.Costs, coresys.Cost{Name: fmt.Sprint("S", i), Spent: time.Duration(100-i) * time.Millisecond})
	}
	for _, f := range slowFields(slow, now.Add(-time.Second), now) {
		f.AddTo(got)
	}
	top, _ := got.Fields["top"].([]any)
	if got.Fields["total_ms"] != 150.0 || got.Fields["since_gc_ms"] != 1000.0 || len(top) != paceTop || top[0] != "S0 100.0" {
		t.Errorf("內容錯誤：%v", got.Fields)
	}
}

// 每五分鐘算一次平均與最長，之後重新開始算。
func TestPace(t *testing.T) {
	var p pace
	at := time.Unix(1000, 0)
	for _, spent := range []time.Duration{10, 30} {
		if fields := p.add(spent*time.Millisecond, at, nil, nil); fields != nil {
			t.Fatalf("時間還沒到就回報了：%v", fields)
		}
	}
	got := zapcore.NewMapObjectEncoder()
	costs := func() []coresys.Cost {
		return []coresys.Cost{{Name: "CombatSystem", Spent: paceEvery / 4}, {Name: "RegenSystem", Spent: 3 * time.Millisecond}}
	}
	packets := func() []coresys.Cost { return []coresys.Cost{{Name: "走路", Spent: 6 * time.Millisecond}} }
	for _, f := range p.add(50*time.Millisecond, at.Add(paceEvery), costs, packets) {
		f.AddTo(got)
	}
	if got.Fields["average_ms"] != 30.0 || got.Fields["worst_ms"] != 50.0 || got.Fields["ticks"] != int64(3) {
		t.Errorf("平均 30、最長 50、3 圈，結果是 %v", got.Fields)
	}
	if top := fmt.Sprint(got.Fields["top"]); got.Fields["busy_percent"] != int64(25) || top != "[CombatSystem 25000.0 RegenSystem 1.0]" {
		t.Errorf("四分之一的時間在忙，要列出最花時間的系統每圈花多久：%v", got.Fields)
	}
	if fmt.Sprint(got.Fields["packets"]) != "[走路 2.0]" {
		t.Errorf("要列出各種封包每圈花多久：%v", got.Fields["packets"])
	}
	if p.ticks != 0 || p.worst != 0 || !p.since.Equal(at.Add(paceEvery)) {
		t.Errorf("回報後要重新開始算：%+v", p)
	}
}
