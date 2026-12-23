package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

const corpseTicks = 51

// 怪物技能召喚的小怪不掉寶，屍體消失後從世界移除；同一種怪自然出現時照常掉寶。
func TestMonsterSummonsDropNothingAndDisappear(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.deps.Config.Rates.DropRate, w.deps.Config.Rates.GoldRate = 1e6, 1e6 // 有設定的一定掉
	const orc = 45008
	tmpl := w.deps.Npcs.Get(orc)
	if tmpl == nil || len(w.deps.Drops.Get(orc)) == 0 {
		t.Fatal("測試用的怪物應有掉落設定")
	}
	respawn := NewNpcRespawnSystem(w.deps.World, w.deps.MapData, w.deps)
	kill := func(npc *world.NpcInfo) int {
		before := len(p.Inv.Items)
		handleNpcDeath(npc, p, nil, w.deps)
		for range corpseTicks {
			respawn.Update(0)
		}
		return len(p.Inv.Items) - before
	}

	boss := newRuntimeNpcFromTemplate(tmpl, p.X, p.Y+1, p.MapID, 0, 0, 0, w.deps.SprTable)
	w.deps.World.AddNpc(boss)
	if !w.npcAI.executeNpcSummon(boss, orc, 3, 3, 0) || w.deps.World.NpcCount() != 4 {
		t.Fatalf("應召喚 3 隻，世界中有 %d 隻", w.deps.World.NpcCount())
	}
	for _, npc := range append([]*world.NpcInfo(nil), w.deps.World.NpcList()...) {
		if npc == boss {
			continue
		}
		if n := kill(npc); n != 0 {
			t.Fatalf("召喚的小怪掉了 %d 樣道具", n)
		}
	}
	if n := w.deps.World.NpcCount(); n != 1 {
		t.Fatalf("小怪的屍體消失後應移出世界，還有 %d 隻", n)
	}
	if n := kill(boss); n == 0 {
		t.Fatal("自然出現的怪應照常掉寶")
	}
	w.drain()
}

// 隊長反覆重生時，世界裡的怪物數量不可越來越多。
func TestMobGroupRespawnDoesNotAccumulate(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	const orc = 45008
	tmpl := w.deps.Npcs.Get(orc)
	group := &data.MobGroup{Minions: []data.MinionEntry{{NpcID: orc, Count: 2}}}
	leader := newRuntimeNpcFromTemplate(tmpl, p.X, p.Y+1, p.MapID, 0, 0, 1, w.deps.SprTable)
	w.deps.World.AddNpc(leader)
	respawn := NewNpcRespawnSystem(w.deps.World, w.deps.MapData, w.deps)
	for round := range 5 {
		respawn.respawnMobGroup(leader, group)
		if n := w.deps.World.NpcCount(); n != 3 {
			t.Fatalf("第 %d 輪世界中有 %d 隻，應為 3", round+1, n)
		}
		for _, npc := range append([]*world.NpcInfo(nil), w.deps.World.NpcList()...) {
			handleNpcDeath(npc, p, nil, w.deps)
		}
		for range corpseTicks + 5 { // 屍體消失後，隊長再等 1 秒重生
			respawn.Update(0)
		}
		if n := w.deps.World.NpcCount(); n != 1 || leader.Dead {
			t.Fatalf("第 %d 輪應只剩重生的隊長，有 %d 隻 dead=%v", round+1, n, leader.Dead)
		}
	}
	w.drain()
}
