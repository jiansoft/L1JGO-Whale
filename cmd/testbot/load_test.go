package main

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

func TestLoadConfigValidate(t *testing.T) {
	valid := loadConfig{bots: 10, duration: time.Minute, move: time.Second, attack: time.Second, chat: time.Second}
	tests := []struct {
		name      string
		change    func(*loadConfig)
		addrGiven bool
		wantErr   bool
	}{
		{"正常", func(*loadConfig) {}, true, false},
		{"沒有指定伺服器", func(*loadConfig) {}, false, true},
		{"人數過多", func(c *loadConfig) { c.bots = 10000 }, true, true},
		{"攻擊間隔為 0", func(c *loadConfig) { c.attack = 0 }, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := valid
			tt.change(&cfg)
			if err := cfg.validate(tt.addrGiven); (err != nil) != tt.wantErr {
				t.Fatalf("validate() = %v，wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestLatencySummary(t *testing.T) {
	if got := latencySummary(nil); got != "沒有樣本" {
		t.Fatalf("沒有樣本時 = %q", got)
	}
	samples := make([]time.Duration, 0, 101)
	for i := 100; i >= 0; i-- {
		samples = append(samples, time.Duration(i)*time.Millisecond)
	}
	if got, want := latencySummary(samples), "p50=50ms p95=95ms p99=99ms 最大=100ms（101 筆）"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestHeadingToFollowsStep(t *testing.T) {
	from := point{100, 100}
	for h := range byte(8) {
		if got := from.headingTo(from.step(h)); got != h {
			t.Errorf("朝向 %d 算成 %d", h, got)
		}
	}
	if got := from.headingTo(point{90, 103}); got != 5 {
		t.Errorf("左下方應為 5，got %d", got)
	}
}

// 機器人要能從伺服器的封包認出自己、追蹤怪物，並避開被佔住的格子。
func TestLoadBotObserve(t *testing.T) {
	b := &loadBot{TestClient: &TestClient{charName: "load0001"}, stats: &loadStats{}, others: map[int32]point{}}
	putPlayer := func(id int32, name string, x, y uint16) []byte {
		w := packet.NewWriterWithOpcode(packet.S_OPCODE_PUT_OBJECT)
		w.WriteH(x)
		w.WriteH(y)
		w.WriteD(id)
		w.WriteH(0)
		for range 4 {
			w.WriteC(0)
		}
		w.WriteD(1)
		w.WriteH(0)
		w.WriteS(name)
		return w.Bytes()
	}
	b.observe(putPlayer(7, "load0001", 100, 100))
	b.observe(putPlayer(8, "load0002", 100, 99))
	if !b.entered || b.selfID != 7 || b.self != (point{100, 100}) || len(b.others) != 1 {
		t.Fatalf("沒有認出自己：%+v others=%v", b.self, b.others)
	}

	mob := int32(firstNpcID + 1)
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_MOVE_OBJECT)
	w.WriteD(mob)
	w.WriteH(103)
	w.WriteH(100)
	w.WriteC(6) // 向左走一格
	b.observe(w.Bytes())
	if id, at, ok := b.nearestNpc(); !ok || id != mob || at != (point{102, 100}) {
		t.Fatalf("怪物位置錯誤：%d %v %v", id, at, ok)
	}
	if h, ok := b.freeHeading(0); !ok || h != 1 {
		t.Fatalf("北方有人，應改走東北，got %d %v", h, ok)
	}

	b.spokenAt = time.Now()
	w = packet.NewWriterWithOpcode(packet.S_OPCODE_SAY)
	w.WriteC(0)
	w.WriteD(7)
	b.observe(w.Bytes())
	if len(b.stats.takeLatency()) != 1 || !b.spokenAt.IsZero() {
		t.Fatal("收到自己的話應記錄一筆延遲")
	}

	w = packet.NewWriterWithOpcode(packet.S_OPCODE_HIT_POINT)
	w.WriteD(0)
	b.observe(w.Bytes())
	if !b.dead || b.stats.deaths.Load() != 1 {
		t.Fatal("血量歸零應視為死亡")
	}
	w = packet.NewWriterWithOpcode(packet.S_OPCODE_REMOVE_OBJECT)
	w.WriteD(mob)
	b.observe(w.Bytes())
	b.observe(packet.NewWriterWithOpcode(packet.S_OPCODE_WORLD).Bytes())
	if len(b.others) != 0 {
		t.Fatalf("換地圖後不應留下物件：%v", b.others)
	}
}
