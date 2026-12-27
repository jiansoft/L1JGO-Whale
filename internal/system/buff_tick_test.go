package system

import (
	"reflect"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// tickStates 是各種會不會有事發生的狀態，用來比對一起扣時間和一個一個做的結果。
var tickStates = []func(p *world.PlayerInfo){
	func(*world.PlayerInfo) {},
	func(p *world.PlayerInfo) { p.AddBuff(activeBuff(26, 1000)) },
	func(p *world.PlayerInfo) { p.AddBuff(activeBuff(26, 7)) },
	func(p *world.PlayerInfo) { p.AddBuff(activeBuff(26, 0)) }, // 沒有時限
	func(p *world.PlayerInfo) { p.AddBuff(activeBuff(26, 1)); p.AddBuff(activeBuff(42, 9)) },
	func(p *world.PlayerInfo) {
		p.AddBuff(&world.ActiveBuff{SkillID: 157, TicksLeft: 12, SetParalyzed: true})
		p.Paralyzed = true
	},
	func(p *world.PlayerInfo) { p.HasteTicks, p.BraveTicks, p.WisdomTicks = 5, 50, 1 },
	func(p *world.PlayerInfo) { p.PinkName, p.PinkNameTicks = true, 6 },
	func(p *world.PlayerInfo) {
		p.PoisonType, p.PoisonTicksLeft, p.PoisonDmgAmount, p.PoisonDmgIntervalTicks = 1, 30, 3, 4
	},
	func(p *world.PlayerInfo) { p.CurseType, p.CurseTicksLeft = 1, 4 },
	func(p *world.PlayerInfo) { p.Level = 60 },
	func(p *world.PlayerInfo) { p.HellTime = 30 },
	func(p *world.PlayerInfo) {
		p.Inv.Items = append(p.Inv.Items, &world.InvItem{ObjectID: 1, ItemID: 1, Count: 1, DmgByMagic: 5, DmgMagicExpiry: 8})
	},
	func(p *world.PlayerInfo) {
		p.Inv.Items = append(p.Inv.Items, &world.InvItem{ObjectID: 1, ItemID: 20011, Count: 1, AcByMagic: 3, AcMagicExpiry: 8})
	},
	func(p *world.PlayerInfo) {
		p.Inv.Items = append(p.Inv.Items, &world.InvItem{ObjectID: 1, ItemID: 40001, Count: 1, Lit: true, LightFuel: 2})
	},
}

// 幾個核心一起扣時間，結果要和一個一個做的一樣。
func TestBuffTickTogether(t *testing.T) {
	const people = 2*buffShare + 90
	w, one := newFullWorld(t), newFullWorld(t)
	sys := NewBuffTickSystem(w.deps.World, w.deps)
	var together, alone []*world.PlayerInfo
	for i := range int32(people) {
		for _, side := range []struct {
			w    *fullWorld
			list *[]*world.PlayerInfo
		}{{w, &together}, {one, &alone}} {
			p := side.w.player(t, i+1, "甲")
			side.w.deps.World.UpdatePosition(p.SessionID, sweepX+i%40*30, sweepY+i/40*30, sweepMap, 0)
			handler.SyncBaseACMR(p)
			tickStates[int(i)%len(tickStates)](p)
			*side.list = append(*side.list, p)
		}
	}
	quiet := 0
	for tick := range uint64(20) {
		sys.Update(0)
		for i := range sys.quiet {
			if sys.quiet[i] {
				quiet++
			}
		}
		for _, p := range alone {
			tickPlayer(p, (tick+1+p.SessionID)%secondTurns == 0, one.deps)
		}
		w.drain()
		one.drain()
	}
	if quiet < 20*people/2 || quiet == 20*people {
		t.Errorf("%d 人次裡有 %d 人次只要扣時間", 20*people, quiet)
	}
	for i, p := range together {
		q := alone[i]
		if !reflect.DeepEqual(p.ActiveBuffs, q.ActiveBuffs) || !reflect.DeepEqual(p.Inv.Items, q.Inv.Items) {
			t.Errorf("狀態 %d：身上 %v，應為 %v", i%len(tickStates), p.ActiveBuffs, q.ActiveBuffs)
		}
		mine := []any{p.AC, p.BaseMR, p.HP, p.HasteTicks, p.BraveTicks, p.WisdomTicks, p.PinkName, p.PinkNameTicks, p.PoisonType, p.PoisonTicksLeft, p.CurseType, p.CurseTicksLeft, p.Paralyzed, p.HellTime, p.Dirty}
		want := []any{q.AC, q.BaseMR, q.HP, q.HasteTicks, q.BraveTicks, q.WisdomTicks, q.PinkName, q.PinkNameTicks, q.PoisonType, q.PoisonTicksLeft, q.CurseType, q.CurseTicksLeft, q.Paralyzed, q.HellTime, q.Dirty}
		if !reflect.DeepEqual(mine, want) {
			t.Errorf("狀態 %d：%v，應為 %v", i%len(tickStates), mine, want)
		}
	}
}

// 只扣時間的那一條路不會漏掉要做的事：說沒事的人，照原本的方式做也不會送封包、不會變動。
func TestQuietTickHasNothingToDo(t *testing.T) {
	w := newFullWorld(t)
	for i, setup := range tickStates {
		p := w.player(t, 1, "甲")
		handler.SyncBaseACMR(p)
		setup(p)
		for tick := range 30 {
			w.drain()
			p.Dirty = false
			second := tick%secondTurns == 0
			quiet := quietTick(p, second, w.deps)
			tickPlayer(p, second, w.deps)
			if sent := drainSkillTestPackets(p.Session); quiet && (len(sent) > 0 || p.Dirty) {
				t.Errorf("狀態 %d 第 %d 個 tick：說沒事，卻送了 %d 個封包，變動=%v", i, tick, len(sent), p.Dirty)
			}
		}
		w.deps.World.RemovePlayer(p.SessionID)
	}
}

// 從來沒有任何狀態的人打了別人，粉紅名也要會消失。
func TestPinkNameFadesWithoutBuffs(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	handler.SyncBaseACMR(p)
	p.ActiveBuffs, p.PinkName, p.PinkNameTicks = nil, true, 3
	sys := NewBuffTickSystem(w.deps.World, w.deps)
	for range 3 {
		sys.Update(0)
	}
	if p.PinkName {
		t.Error("時間到了還是粉紅名")
	}
	p.PinkName, p.PinkNameTicks = true, 3
	for range 3 {
		tickPlayer(p, false, w.deps)
	}
	if p.PinkName {
		t.Error("一個一個做時，時間到了還是粉紅名")
	}
}
