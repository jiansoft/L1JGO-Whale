package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// castleAtWar 讓所有城堡都在攻城戰中，而且每個人都宣戰了；不然守護塔打不倒。
type castleAtWar struct{ handler.CastleManager }

func (castleAtWar) IsWarNow(int32) bool { return true }

func (castleAtWar) CanDamageTower(*world.PlayerInfo, *world.NpcInfo) bool { return true }

// 塔與投石車死亡不給經驗也不重生；群體隊長死亡時依設定解散或讓下一隻接任。
func TestSpecialNpcDeaths(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	nearby := []*world.PlayerInfo{p}
	w.deps.Castle = &castleAtWar{CastleManager: w.deps.Castle}
	for _, impl := range []string{"L1Tower", "L1Catapult"} {
		n := w.npc(t, 45005, p.X+1, p.Y)
		n.Impl, n.Exp = impl, 1000
		exp := p.Exp
		if res := w.combat.HandleNpcDeath(n, p, nearby); res != nil {
			t.Errorf("%s 死亡不應有擊殺結果", impl)
		}
		if !n.Dead || p.Exp != exp || n.DeleteTimer != 50 {
			t.Errorf("%s：死亡=%v 經驗 %d→%d", impl, n.Dead, exp, p.Exp)
		}
	}

	group := func(remove bool) (*world.NpcInfo, []*world.NpcInfo) {
		leader := w.npc(t, 45005, p.X+2, p.Y)
		a, b := w.npc(t, 45005, p.X+3, p.Y), w.npc(t, 45005, p.X+4, p.Y)
		gi := &world.MobGroupInfo{Leader: leader, Members: []*world.NpcInfo{leader, a, b}, RemoveGroupOnDeath: remove}
		for _, m := range gi.Members {
			m.GroupInfo, m.RespawnDelay = gi, 30
		}
		return leader, []*world.NpcInfo{a, b}
	}
	leader, rest := group(true)
	handleMobGroupDeath(leader)
	for _, m := range rest {
		if m.GroupInfo != nil || !m.IsMinion || m.RespawnDelay != 0 {
			t.Fatal("隊長死亡且設定解散時，隊員不應再重生")
		}
	}
	leader, rest = group(false)
	gi := leader.GroupInfo
	handleMobGroupDeath(rest[1]) // 一般隊員死亡
	if len(gi.Members) != 2 || gi.Leader != leader {
		t.Fatal("隊員死亡只應從名單移除")
	}
	handleMobGroupDeath(leader)
	if gi.Leader != rest[0] {
		t.Fatal("隊長死亡應由下一隻接任")
	}
	handleMobGroupDeath(w.npc(t, 45005, p.X, p.Y+3)) // 沒有群體
}

// 經驗值變動帶動升降級：升級回滿血，降級扣回上限，上限 99 級。
func TestExpDrivesLevel(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	resetPlayer(p, 1)
	p.Level, p.Exp, p.MaxHP, p.MaxMP, p.HP, p.MP = 1, 0, 20, 5, 1, 1
	target := int32(w.deps.Scripting.ExpForLevel(52))
	addExp(p, target, w.deps)
	if p.Level != 52 || p.HP != p.MaxHP || p.MaxHP <= 20 {
		t.Fatalf("升到 52 級：等級=%d HP=%d/%d", p.Level, p.HP, p.MaxHP)
	}
	hp := p.MaxHP
	addExp(p, -(target - int32(w.deps.Scripting.ExpForLevel(40))), w.deps)
	if p.Level != 40 || p.MaxHP >= hp || p.HP > p.MaxHP {
		t.Fatalf("降到 40 級：等級=%d HP=%d/%d", p.Level, p.HP, p.MaxHP)
	}
	addExp(p, 2_000_000_000, w.deps)
	if p.Level != 99 || p.Exp != playerMaxExp {
		t.Fatalf("經驗上限：等級=%d 經驗=%d", p.Level, p.Exp)
	}
	// 降到 1 級時 HP/MP 上限不會變成 0 以下
	p.MaxHP, p.MaxMP = 2, 1
	addExp(p, -playerMaxExp, w.deps)
	if p.Level != 1 || p.MaxHP < 1 || p.MaxMP < 0 {
		t.Fatalf("降到 1 級：等級=%d 上限 %d/%d", p.Level, p.MaxHP, p.MaxMP)
	}
	w.drain()
}

// 擊殺一般怪物後狩獵數量加 1，狀態封包跟著重送。
func TestMonsterKillCount(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	w.drain()
	n := w.npc(t, 45005, p.X+1, p.Y)
	n.Exp = 10
	w.combat.HandleNpcDeath(n, p, []*world.PlayerInfo{p})
	if p.MonsKill != 1 {
		t.Fatalf("狩獵數量=%d", p.MonsKill)
	}
}
