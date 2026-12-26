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
			if sys.tickNpc(n, glance{}); !reflect.DeepEqual(before, *n) {
				t.Errorf("%s：跳過的怪物其實有事要做\n之前 %+v\n之後 %+v", tt.name, before, *n)
			}
		}
	}
}

// 事先由幾個核心看好附近有誰，結果要和輪到自己才看一樣：找最近的、能打的人；看好的人剛被打倒時換別人。
func TestMonstersLookAheadTogether(t *testing.T) {
	ws := world.NewState()
	sys := NewNpcAISystem(ws, &handler.Deps{World: ws, Scripting: scripting.NewEngine(zap.NewNop()), Log: zap.NewNop()})
	player := func(id, x, y int32) *world.PlayerInfo {
		p := &world.PlayerInfo{SessionID: uint64(id), Session: newSkillTestSession(t, uint64(id)), CharID: id, X: x, Y: y, MapID: 4, HP: 50, MaxHP: 50, Level: 10}
		ws.AddPlayer(p)
		return p
	}
	const packs = 3 * glanceShare
	var mobs []*world.NpcInfo
	for i := range int32(packs) { // 每隻怪物旁邊都有一個人，再加一個更近但打不得的
		at := 1000 + i*100
		n := &world.NpcInfo{ID: 200_000_000 + i, NpcID: 45005, Impl: "L1Monster", X: at, Y: at, SpawnX: at, SpawnY: at, MapID: 4, SpawnMapID: 4, HP: 10, MaxHP: 10, MoveSpeed: 640, Agro: true}
		ws.AddNpc(n)
		mobs = append(mobs, n)
		player(1+i, at+5, at)
		player(10_001+i, at+2, at).Dead = true
	}
	far := &world.NpcInfo{ID: 300_000_000, NpcID: 45005, Impl: "L1Monster", X: 990, Y: 1000, SpawnX: 990, SpawnY: 1000, MapID: 4, SpawnMapID: 4, HP: 10, MaxHP: 10, MoveSpeed: 640, Agro: true}
	ws.AddNpc(far) // 看得到人，但離超過 8 格
	sys.Update(0)
	for i, n := range mobs {
		if n.AggroTarget != uint64(i+1) {
			t.Fatalf("第 %d 隻的目標是 %d，應該是 %d", i, n.AggroTarget, i+1)
		}
	}
	if far.AggroTarget != 0 {
		t.Errorf("太遠的人不該被盯上，目標是 %d", far.AggroTarget)
	}
	if n := len(sys.seen); n != packs+1 || sys.seen[0] != (glance{}) {
		t.Errorf("看完要清掉，不然會留著離線的人：%d 個，第一個 %+v", n, sys.seen[0])
	}

	mob := mobs[0]
	mob.AggroTarget = 0
	seen := sys.look(mob)
	seen.prey.Dead = true
	next := player(20_001, mob.X+7, mob.Y)
	if sys.monsterTurn(mob, seen); mob.AggroTarget != next.SessionID {
		t.Errorf("看好的人已經倒下，目標應該換成 %d，結果是 %d", next.SessionID, mob.AggroTarget)
	}
}

// 幾萬隻怪物分給幾個核心篩選，順序要和原來一樣，被移走的不再行動。
func TestAwakeKeepsOrder(t *testing.T) {
	ws := world.NewState()
	sys := NewNpcAISystem(ws, &handler.Deps{World: ws, Scripting: scripting.NewEngine(zap.NewNop()), Log: zap.NewNop()})
	var want []*world.NpcInfo
	for i := range int32(4*sieveShare + 5) {
		n := &world.NpcInfo{ID: 1 + i, Impl: "L1Monster", X: i, SpawnX: i, MapID: 4, SpawnMapID: 4}
		if i%3 == 0 {
			n.MoveTimer = 2
			want = append(want, n)
		}
		ws.AddNpc(n)
	}
	for range 2 { // 重複使用同一塊記憶體也要正確
		if got := sys.awake.pick(ws.NpcList(), func(n *world.NpcInfo) bool { return !sys.resting(n) }); !slices.Equal(got, want) {
			t.Fatalf("挑出 %d 隻，應該是 %d 隻而且順序一樣", len(got), len(want))
		}
	}
	sys.Update(0)
	if want[0].MoveTimer != 1 || want[len(want)-1].MoveTimer != 1 {
		t.Error("挑出來的怪物都要行動")
	}
}
