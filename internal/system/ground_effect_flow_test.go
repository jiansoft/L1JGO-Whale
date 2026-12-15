package system

// 火牆、毒雲與立方：只傷害敵方，到期移除。

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/world"
)

func TestGroundEffectsHitOnlyEnemies(t *testing.T) {
	w := newFullWorld(t)
	owner := w.player(t, 1, "甲")
	w.inField(t, owner)
	ally := w.player(t, 2, "乙")
	enemy := w.player(t, 3, "丙")
	ws := w.deps.World
	s := NewGroundEffectSystem(ws, w.deps)
	s.Phase()
	x, y := owner.X, owner.Y

	var typ world.GroundEffectType
	place := func() {
		for _, pl := range []*world.PlayerInfo{owner, ally, enemy} {
			pl.Dead, pl.Paralyzed, pl.ActiveBuffs = false, false, nil
			pl.PoisonType = 0
			pl.HP, pl.MaxHP, pl.MP, pl.MaxMP = 500, 500, 100, 200
		}
		ws.UpdatePosition(owner.SessionID, x, y, owner.MapID, 0)
		ws.UpdatePosition(ally.SessionID, x+1, y, owner.MapID, 0)
		ws.UpdatePosition(enemy.SessionID, x, y+1, owner.MapID, 0)
		if typ == world.GroundEffectPoisonCloud {
			// 毒雲只影響站在同一格的人
			ws.UpdatePosition(owner.SessionID, x, y-1, owner.MapID, 0)
			ws.UpdatePosition(enemy.SessionID, x, y, owner.MapID, 0)
		}
		owner.ClanID, ally.ClanID, enemy.ClanID = 7, 7, 0
	}
	for _, typ = range []world.GroundEffectType{
		world.GroundEffectFireWall, world.GroundEffectCubeIgnition, world.GroundEffectCubeQuake,
		world.GroundEffectCubeShock, world.GroundEffectCubeBalance, world.GroundEffectPoisonCloud,
	} {
		place()
		mob := w.npc(t, 45005, x+1, y+1)
		mob.Impl, mob.HP, mob.MaxHP = "L1Monster", 1000, 1000
		effect := &world.GroundEffect{ID: world.NextGroundEffectID(), Type: typ, SkillID: 205, X: x, Y: y,
			MapID: owner.MapID, OwnerCharID: owner.CharID, OwnerSession: owner.SessionID, OwnerName: owner.Name,
			OwnerIntel: 30, OwnerClanID: 7, TicksLeft: 200}
		ws.AddGroundEffect(effect)
		for range 120 {
			s.Update(200 * time.Millisecond)
			w.deps.Skill.TickPlayerBuffs(enemy)
			w.drain()
		}
		// 平衡立方依 Java 對範圍內所有人每 5 秒扣 25 HP、回 5 MP，不分敵我
		if typ != world.GroundEffectCubeBalance && (owner.HP != 500 || ally.HP != 500) {
			t.Errorf("類型 %d：施法者 HP=%d 盟友 HP=%d", typ, owner.HP, ally.HP)
		}
		switch typ {
		case world.GroundEffectPoisonCloud:
			// 毒雲讓人中毒，扣血由中毒系統負責
			if enemy.PoisonType != 1 || owner.PoisonType != 0 {
				t.Errorf("毒雲：敵人中毒=%d 旁邊的施法者中毒=%d", enemy.PoisonType, owner.PoisonType)
			}
		case world.GroundEffectFireWall, world.GroundEffectCubeIgnition:
			if enemy.HP >= 500 && mob.HP >= 1000 {
				t.Errorf("類型 %d：敵人與怪物都沒受傷", typ)
			}
		}
		if typ == world.GroundEffectCubeBalance && (enemy.HP >= 500 || owner.HP >= 500 || owner.MP <= 100) {
			t.Errorf("平衡立方：敵人 HP=%d 施法者 HP=%d MP=%d", enemy.HP, owner.HP, owner.MP)
		}
		for range 100 {
			s.Update(200 * time.Millisecond)
		}
		if ws.GetGroundEffect(effect.ID) != nil {
			t.Errorf("類型 %d：到期後仍存在", typ)
		}
		ws.RemoveNpc(mob.ID)
		w.drain()
	}

	// 低血量的敵人與怪物被火牆燒死
	place()
	enemy.HP = 1
	mob := w.npc(t, 45005, x+1, y+1)
	mob.Impl, mob.HP, mob.MaxHP = "L1Monster", 1, 1000
	ws.AddGroundEffect(&world.GroundEffect{ID: world.NextGroundEffectID(), Type: world.GroundEffectFireWall,
		X: x, Y: y, MapID: owner.MapID, OwnerCharID: owner.CharID, OwnerIntel: 30, TicksLeft: 50})
	for range 20 {
		s.Update(200 * time.Millisecond)
		w.drain()
	}
	if !enemy.Dead || !mob.Dead {
		t.Errorf("火牆應燒死：敵人死亡=%v 怪物死亡=%v", enemy.Dead, mob.Dead)
	}

	// 絕對屏障與立方免疫狀態不受傷
	place()
	enemy.AbsoluteBarrier = true
	ws.AddGroundEffect(&world.GroundEffect{ID: world.NextGroundEffectID(), Type: world.GroundEffectCubeIgnition,
		X: x, Y: y, MapID: owner.MapID, OwnerCharID: owner.CharID, TicksLeft: 50})
	for range 45 {
		s.Update(200 * time.Millisecond)
		w.drain()
	}
	if enemy.HP != 500 {
		t.Errorf("絕對屏障下仍扣 HP：%d", enemy.HP)
	}
}
