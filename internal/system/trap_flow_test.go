package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// 治療、召怪、傳送陷阱與陷阱重生。
func TestTrapKinds(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	ts := w.deps.Trap.(*TrapSystem)
	trap := func(tpl data.TrapTemplate) *world.TrapInstance {
		return &world.TrapInstance{Template: &tpl, X: p.X, Y: p.Y, MapID: p.MapID, Alive: true,
			Spawn: &data.TrapSpawn{TrapID: tpl.TrapID, MapID: int32(p.MapID), X: p.X, Y: p.Y, Count: 1}}
	}
	fire := func(tr *world.TrapInstance) {
		ts.TriggerTraps(p.Session, p, []*world.TrapInstance{tr})
		w.drain()
	}

	p.HP, p.MaxHP = 100, 1000
	fire(trap(data.TrapTemplate{TrapID: 1, Type: 2, GfxID: 1, Base: 50, Dice: 6, DiceCount: 2}))
	if p.HP < 152 || p.HP > 162 {
		t.Fatalf("治療陷阱：HP=%d", p.HP)
	}
	p.HP = 995
	fire(trap(data.TrapTemplate{TrapID: 1, Type: 2, Base: 50}))
	if p.HP != 1000 {
		t.Fatalf("治療不應超過上限：%d", p.HP)
	}
	fire(trap(data.TrapTemplate{TrapID: 1, Type: 2}))
	fire(trap(data.TrapTemplate{TrapID: 1, Type: 1, Base: 5, Dice: 3, DiceCount: 2}))
	if p.HP > 995 || p.HP < 989 {
		t.Fatalf("傷害陷阱：HP=%d", p.HP)
	}
	p.HP = 3
	fire(trap(data.TrapTemplate{TrapID: 1, Type: 1, Base: 50}))
	if p.HP != 0 || !p.Dead {
		t.Fatalf("陷阱應打死人：HP=%d 死亡=%v", p.HP, p.Dead)
	}
	fire(trap(data.TrapTemplate{TrapID: 1, Type: 2, Base: 50}))
	if p.HP != 0 {
		t.Fatal("死人不會再踩到陷阱")
	}
	p.Dead, p.HP, p.AccessLevel = false, 3, 200
	fire(trap(data.TrapTemplate{TrapID: 1, Type: 1, Base: 50}))
	if p.HP != 1 || p.Dead {
		t.Fatalf("GM 不會被陷阱打死：HP=%d", p.HP)
	}
	p.HP, p.AccessLevel = 1000, 0

	before := len(w.deps.World.NpcList())
	fire(trap(data.TrapTemplate{TrapID: 1, Type: 3, MonsterNpcID: 45005, MonsterCount: 3}))
	if got := len(w.deps.World.NpcList()) - before; got != 3 {
		t.Fatalf("召怪陷阱應叫出 3 隻，實際 %d", got)
	}
	for _, n := range w.deps.World.NpcList() {
		if n.NpcID == 45005 && chebyshevDist(n.X, n.Y, p.X, p.Y) > 5 {
			t.Errorf("怪物離玩家太遠：(%d,%d)", n.X, n.Y)
		}
	}
	fire(trap(data.TrapTemplate{TrapID: 1, Type: 3, MonsterNpcID: 99999999, MonsterCount: 1}))
	fire(trap(data.TrapTemplate{TrapID: 1, Type: 3, MonsterNpcID: 45005}))
	fire(trap(data.TrapTemplate{TrapID: 1, Type: 3}))

	fire(trap(data.TrapTemplate{TrapID: 1, Type: 6}))
	fire(trap(data.TrapTemplate{TrapID: 1, Type: 6, GfxID: 1, TeleportX: 33430, TeleportY: 32815, TeleportMapID: 4}))
	if p.X != 33430 || p.Y != 32815 {
		t.Fatalf("傳送陷阱：(%d,%d)", p.X, p.Y)
	}

	// 已停用的陷阱不會再觸發；重生系統讓有重生秒數的陷阱回來
	dead := trap(data.TrapTemplate{TrapID: 1, Type: 1, Base: 500})
	dead.Alive = false
	fire(dead)
	if p.HP != 1000 {
		t.Fatal("停用中的陷阱不應觸發")
	}
	rs := NewTrapRespawnSystem(w.deps.TrapMgr)
	rs.Phase()
	rs.Update(time.Second)
}
