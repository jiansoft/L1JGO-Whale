package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 旅館房間與世界樹旁（只有妖精）每次多回 5 HP、3 MP；狂暴術期間不回血，太餓時加成也不算。
func TestRegenRestingPlaces(t *testing.T) {
	w := newFullWorld(t)
	regen := NewRegenSystem(w.deps.World, w.deps.Scripting, nil, w.deps.Config)
	p := w.player(t, 1, "甲")
	for _, tt := range []struct {
		name    string
		class   int16
		mapID   int16
		x, y    int32
		berserk bool
		food    int16
		hp, mp  int32
	}{
		{"野外", 1, 4, 33100, 32700, false, 100, 1, 1},
		{"旅館房間", 1, 16384, 32745, 32803, false, 100, 6, 4},
		{"旅館會議室", 1, 25088, 32744, 32807, false, 100, 6, 4},
		{"不是旅館的地圖", 1, 16385, 32745, 32803, false, 100, 1, 1},
		{"妖精在世界樹旁", classElf, 4, 33060, 32340, false, 100, 6, 4},
		{"妖精離世界樹太遠", classElf, 4, 33075, 32340, false, 100, 1, 1},
		{"騎士在世界樹旁", 1, 4, 33060, 32340, false, 100, 1, 1},
		{"旅館裡用狂暴術", 1, 16384, 32745, 32803, true, 100, 0, 4},
		{"旅館裡太餓", 1, 16384, 32745, 32803, false, 1, 0, 0},
	} {
		resetPlayer(p, tt.class)
		p.Con, p.Wis, p.Food = 10, 10, tt.food
		p.MapID, p.X, p.Y = tt.mapID, tt.x, tt.y
		if tt.berserk {
			p.AddBuff(activeBuff(buffBerserk, 100))
		}
		p.RegenHPAcc = 1000
		regen.tickHPRegen(p)
		regen.tickMPRegen(p)
		if hp, mp := p.HP-500, p.MP-500; hp != tt.hp || mp != tt.mp {
			t.Errorf("%s：回了 %d HP、%d MP，應為 %d、%d", tt.name, hp, mp, tt.hp, tt.mp)
		}
		w.drain()
	}
}

// 一秒內走路回復減半、攻擊剩四分之一；兩種都做時以攻擊計，停下來就恢復。
func TestRegenSlowsWhileActing(t *testing.T) {
	w := newFullWorld(t)
	regen := NewRegenSystem(w.deps.World, w.deps.Scripting, nil, w.deps.Config)
	p := w.player(t, 1, "甲")
	walk := func() {
		b := packet.NewWriterWithOpcode(0)
		b.WriteH(0)
		b.WriteH(0)
		b.WriteC(byte(p.X % 2 * 4)) // 來回走
		handler.HandleMove(p.Session, packet.NewReader(append(b.RawBytes(), 0, 0)), w.deps)
	}
	swing := func() {
		p.AttackGate = world.ActionGate{} // 測試不等真實時間，不讓攻擊頻率檢查擋下
		b := packet.NewWriterWithOpcode(0)
		b.WriteD(0)
		b.WriteH(uint16(p.X + 1))
		b.WriteH(uint16(p.Y))
		handler.HandleAttack(p.Session, packet.NewReader(append(b.RawBytes(), 0, 0)), w.deps)
	}
	for _, tt := range []struct {
		name    string
		acts    []func()
		barrier bool
		seconds int // 回一次魔要幾秒
	}{
		{"站著", nil, false, 16},
		{"走路", []func(){walk}, false, 32},
		{"攻擊", []func(){swing}, false, 64},
		{"攻擊後走路", []func(){swing, walk}, false, 64},
	} {
		resetPlayer(p, 1)
		w.place(p, duelX, duelY)
		p.Food, p.MP = 100, 0
		seconds := 0
		for ; p.MP == 0 && seconds < 200; seconds++ {
			for _, act := range tt.acts {
				act()
			}
			for range 5 {
				regen.Update(0)
			}
			w.drain()
		}
		if seconds != tt.seconds {
			t.Errorf("%s：%d 秒回一次魔，應為 %d", tt.name, seconds, tt.seconds)
		}
	}

	// 絕對屏障中走路不影響
	p.AbsoluteBarrier, p.RegenPace = true, 0
	walk()
	if p.RegenPoints() != world.RegenIdle {
		t.Error("絕對屏障中走路不應減慢回復")
	}
}
