package system

import (
	"testing"
	"time"
)

// 物理技能的傷害照 l1j-tw：（等級骰 + 力量/2 + 1 + 加成）× 倍率 / 10，低於 10 級的怪物再加 10。
func TestMobPhysicalSkillDamage(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	p.AC = 100
	w.inField(t, p)
	for _, tt := range []struct {
		name     string
		npcID    int32
		leverage int
		broken   bool
		low, top int32
	}{
		{"雪人 1.1 倍", 46129, 11, false, 8, 48},       // 37 級、力量 14：8～44 的 1.1 倍
		{"安塔瑞斯 15 倍", 97006, 150, false, 615, 1800}, // 80 級、力量 80：41～120 的 15 倍
		{"低等怪物 0.4 倍", 97000, 4, false, 6, 6},       // 2 級、力量 10：16～17 的 0.4 倍
		{"武器被弱化時減半", 97006, 150, true, 307, 900},    // 只有一半
	} {
		t.Run(tt.name, func(t *testing.T) {
			mob := w.npc(t, tt.npcID, p.X+1, p.Y)
			defer w.deps.World.RemoveNpc(mob.ID)
			mob.WeaponBroken = tt.broken
			if mob.StrongerAtNight() {
				t.Fatal("要用夜晚不會變強的怪物，結果才不受時間影響")
			}
			low, top, sum, hits := int32(1<<30), int32(0), 0, 0
			for range 6000 {
				damage, hit := w.npcAI.npcPhysicalSkillDamage(mob, p, tt.leverage)
				if !hit {
					continue
				}
				low, top, sum, hits = min(low, damage), max(top, damage), sum+int(damage), hits+1
			}
			if hits == 0 || low < tt.low || top > tt.top {
				t.Fatalf("傷害 %d～%d，應在 %d～%d", low, top, tt.low, tt.top)
			}
			if avg, want := float64(sum)/float64(hits), float64(tt.low+tt.top)/2; avg < want*0.95 || avg > want*1.05 {
				t.Errorf("平均 %.1f，應接近 %.1f", avg, want)
			}
		})
	}
}

// 怪物施法扣怪物技能表指定的魔力；沒有指定才用技能本身的。
func TestMobSkillMana(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for _, tt := range []struct {
		name     string
		npcID    int32
		distance int32
		cost     int32
	}{
		{"指定的比技能本身少", 46082, 2, 20}, // 火風暴本身 48
		{"指定的比技能本身多", 81343, 1, 30}, // 範圍攻擊本身 0
		{"沒有指定", 81315, 1, 40},      // 龍捲風本身 40
	} {
		t.Run(tt.name, func(t *testing.T) {
			resetPlayer(p, 1)
			w.inField(t, p)
			p.HP, p.MaxHP = 1_000_000, 1_000_000
			mob := w.npc(t, tt.npcID, p.X, p.Y+tt.distance)
			defer w.deps.World.RemoveNpc(mob.ID)
			mob.MP, mob.MaxMP, mob.AggroTarget = 1000, 1000, p.SessionID
			AddHate(mob, p.SessionID, 1)
			for range 2000 {
				w.deps.World.UpdateNpcPosition(mob.ID, p.X, p.Y+tt.distance, 0)
				w.npcAI.Update(200 * time.Millisecond)
				w.drain()
				if mob.MobSkillUseCounts[0] > 0 {
					break
				}
			}
			if mob.MP != 1000-tt.cost {
				t.Errorf("用了 %d 次，魔力剩 %d，應扣 %d", mob.MobSkillUseCounts[0], mob.MP, tt.cost)
			}
		})
	}
}

// 絕對屏障擋得住怪物的物理技能，包括範圍技能掃到的人。
func TestMobPhysicalSkillBlockedByBarrier(t *testing.T) {
	w := newFullWorld(t)
	p, other := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	w.inField(t, p)
	w.deps.World.UpdatePosition(other.SessionID, p.X, p.Y, p.MapID, 0)
	mob := w.npc(t, 97006, p.X+1, p.Y)
	for _, target := range []int32{p.CharID, other.CharID} {
		w.deps.World.GetByCharID(target).AC = 100
	}
	p.HP, p.MaxHP, p.AbsoluteBarrier = 1_000_000, 1_000_000, true
	other.HP, other.MaxHP = 1_000_000, 1_000_000
	for range 50 {
		w.npcAI.executeNpcPhysicalSkill(mob, p, 0, 0, 150, 3, 3, 3)
		w.drain()
	}
	if p.HP != p.MaxHP || other.HP == other.MaxHP {
		t.Errorf("有屏障的人血量 %d，沒有屏障的人 %d", p.HP, other.HP)
	}
}
