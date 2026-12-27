package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 受傷鑽進地下的史巴托五分鐘後回滿血，有人走近就會出來；還沒到時間、沒躲起來、會自己回血的都不變。
func TestBuriedMonsterHealsAfterAWhile(t *testing.T) {
	near := &world.PlayerInfo{X: 101, Y: 100, MapID: 7}
	run := func(change func(*world.NpcInfo), ticks int) *world.NpcInfo {
		ws := world.NewState()
		npc := &world.NpcInfo{ID: 900001, NpcID: 45161, X: 100, Y: 100, MapID: 7, HP: 30, MaxHP: 120}
		setNpcHidden(npc, world.NpcHiddenSink, 13)
		change(npc)
		ws.AddNpc(npc)
		s := NewNpcRespawnSystem(ws, nil, nil)
		for range ticks {
			s.Update(0)
		}
		return npc
	}
	same := func(*world.NpcInfo) {}

	if npc := run(same, buriedHealTicks-1); npc.HP != 30 || npcShouldAppearForPlayerLikeJava(npc, near) {
		t.Errorf("還沒五分鐘不該回血：%d", npc.HP)
	}
	npc := run(same, buriedHealTicks)
	if npc.HP != npc.MaxHP || npc.HiddenStatus != world.NpcHiddenSink || npc.BuriedTicks != 0 {
		t.Errorf("五分鐘後應該還在地下、血是滿的：血 %d 狀態 %d", npc.HP, npc.HiddenStatus)
	}
	if !npcShouldAppearForPlayerLikeJava(npc, near) {
		t.Error("回滿血後有人走近應該出來")
	}
	if npc := run(clearNpcHidden, buriedHealTicks*2); npc.HP != 30 {
		t.Errorf("沒躲起來的不該回血：%d", npc.HP)
	}
	slow := func(npc *world.NpcInfo) { npc.HPRegen = world.NpcRegen{Amount: 1, Interval: buriedHealTicks} }
	if npc := run(slow, buriedHealTicks); npc.HP != 31 {
		t.Errorf("會自己回血的照自己的速度：%d", npc.HP)
	}
	// 出來再躲要重新算
	again := run(same, buriedHealTicks-1)
	clearNpcHidden(again)
	healBuried(again)
	setNpcHidden(again, world.NpcHiddenSink, 13)
	if healBuried(again); again.HP != 30 {
		t.Error("重新躲起來要重新算時間")
	}
}
