package system

import (
	"reflect"
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 每一件事剛好做一次；事情少時自己做，不用找別的核心。
func TestInParallel(t *testing.T) {
	for _, n := range []int{0, 1, 9, 10, 37, 1000} {
		done := make([]int, n)
		workers := inParallel(n, 10, func(worker, from, to int) {
			for i := from; i < to; i++ {
				done[i]++
			}
		})
		if workers < 1 || workers > maxWorkers || workers > max(1, n/10) {
			t.Errorf("%d 件事分給 %d 個核心", n, workers)
		}
		if i := slices.IndexFunc(done, func(times int) bool { return times != 1 }); i >= 0 {
			t.Errorf("%d 件事裡，第 %d 件做了 %d 次", n, i, done[i])
		}
	}
}

// 沒事做的怪物可以跳過，但真的要做事的一隻都不能漏：跳過的怪物拿去跑 AI，也不會有任何改變。
func TestRestingNpcsHaveNothingToDo(t *testing.T) {
	ws := world.NewState()
	ws.AddPlayer(&world.PlayerInfo{SessionID: 1, Session: newSkillTestSession(t, 1), CharID: 1, Name: "路過的人", X: 100, Y: 100, MapID: 4, HP: 50, MaxHP: 50, Level: 10})
	sys := NewNpcAISystem(ws, &handler.Deps{World: ws, Scripting: scripting.NewEngine(zap.NewNop()), Log: zap.NewNop()})
	held := []world.HeldItem{{Item: &world.GroundItem{ID: 9}, Digest: 5}}
	for i, tt := range []struct {
		name string
		rest bool
		set  func(n *world.NpcInfo)
	}{
		{"在原地、附近沒有人", true, func(*world.NpcInfo) {}},
		{"死掉的", true, func(n *world.NpcInfo) { n.Dead = true }},
		{"不會走路的商人", true, func(n *world.NpcInfo) { n.Impl, n.MoveSpeed = "L1Merchant", 0 }},
		{"站著不動的居民", true, func(n *world.NpcInfo) { n.Impl, n.MoveSpeed, n.StandStill = "L1Npc", 640, true }},
		{"會走路的居民", false, func(n *world.NpcInfo) { n.Impl, n.MoveSpeed = "L1Npc", 640 }},
		{"警衛", false, func(n *world.NpcInfo) { n.Impl = "L1Guard" }},
		{"看得到玩家", false, func(n *world.NpcInfo) { n.X, n.Y, n.SpawnX, n.SpawnY = 110, 110, 110, 110 }},
		{"離開原地", false, func(n *world.NpcInfo) { n.X++ }},
		{"有目標", false, func(n *world.NpcInfo) { n.AggroTarget = 1 }},
		{"記恨玩家", false, func(n *world.NpcInfo) { n.HateList = map[uint64]int32{1: 5} }},
		{"剛打過人", false, func(n *world.NpcInfo) { n.AttackTimer = 3 }},
		{"剛走過路", false, func(n *world.NpcInfo) { n.MoveTimer = 3 }},
		{"中毒", false, func(n *world.NpcInfo) { n.PoisonDmgAmt = 3 }},
		{"有異常狀態", false, func(n *world.NpcInfo) { n.ActiveDebuffs = map[int32]int{33: 5} }},
		{"技能還沒好", false, func(n *world.NpcInfo) { n.MobSkillDelayTicks = map[int]int{1: 5} }},
		{"同類技能還沒好", false, func(n *world.NpcInfo) { n.MobSkillTypeDelayTicks = map[int]int{1: 5} }},
		{"撿了東西", false, func(n *world.NpcInfo) { n.Held = held }},
	} {
		at := 5000 + int32(i)*200
		n := &world.NpcInfo{ID: 1000 + int32(i), NpcID: 45005, Impl: "L1Monster", X: at, Y: at, SpawnX: at, SpawnY: at, MapID: 4, SpawnMapID: 4, HP: 10, MaxHP: 10, MoveSpeed: 640, Agro: true}
		tt.set(n)
		ws.AddNpc(n)
		if got := sys.resting(n); got != tt.rest {
			t.Errorf("%s：可以跳過=%v，應該是 %v", tt.name, got, tt.rest)
		}
		if tt.rest && !n.Dead {
			before := *n
			if sys.tickNpc(n); !reflect.DeepEqual(before, *n) {
				t.Errorf("%s：跳過的怪物其實有事要做\n之前 %+v\n之後 %+v", tt.name, before, *n)
			}
		}
	}
}

// 幾萬隻怪物分給幾個核心篩選，順序要和原來一樣，被移走的不再行動。
func TestAwakeKeepsOrder(t *testing.T) {
	ws := world.NewState()
	sys := NewNpcAISystem(ws, &handler.Deps{World: ws, Scripting: scripting.NewEngine(zap.NewNop()), Log: zap.NewNop()})
	var want []*world.NpcInfo
	for i := range int32(4*awakeShare + 5) {
		n := &world.NpcInfo{ID: 1 + i, Impl: "L1Monster", X: i, SpawnX: i, MapID: 4, SpawnMapID: 4}
		if i%3 == 0 {
			n.MoveTimer = 2
			want = append(want, n)
		}
		ws.AddNpc(n)
	}
	for range 2 { // 重複使用同一塊記憶體也要正確
		if got := sys.awake(ws.NpcList()); !slices.Equal(got, want) {
			t.Fatalf("挑出 %d 隻，應該是 %d 隻而且順序一樣", len(got), len(want))
		}
	}
	sys.Update(0)
	if want[0].MoveTimer != 1 || want[len(want)-1].MoveTimer != 1 {
		t.Error("挑出來的怪物都要行動")
	}
}
