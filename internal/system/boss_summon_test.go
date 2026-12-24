package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/world"
)

// fightBoss 讓頭目貼著玩家打一段時間，回報召喚出來的怪物（編號對應數量）。
func fightBoss(t *testing.T, w *fullWorld, p *world.PlayerInfo, npcID int32, hpPercent int32, ticks int) (*world.NpcInfo, map[int32]int) {
	t.Helper()
	resetPlayer(p, 1)
	w.inField(t, p)
	boss := w.npc(t, npcID, p.X, p.Y+1)
	boss.HP = boss.MaxHP * hpPercent / 100
	hp := boss.HP
	AddHate(boss, p.SessionID, 1)
	summoned := make(map[int32]int)
	for range ticks {
		p.HP, p.MaxHP, p.Dead = 1_000_000, 1_000_000, false
		boss.HP, boss.MP, boss.AggroTarget = hp, boss.MaxMP, p.SessionID
		w.deps.World.UpdateNpcPosition(boss.ID, p.X, p.Y+1, 0)
		w.npcAI.Update(200 * time.Millisecond)
		w.drain()
		for _, n := range w.deps.World.NpcList() {
			if n.ID == boss.ID {
				continue
			}
			if !n.Summoned || !n.NoDrop {
				t.Fatalf("%s 召喚的 %s 應標記為召喚物且不掉寶", boss.Name, n.Name)
			}
			summoned[n.NpcID]++
			w.deps.World.RemoveNpc(n.ID) // 清掉，免得格子被佔滿
		}
	}
	return boss, summoned
}

// 開戰時必定召喚一次，之後不再重複。
func TestBossOpeningSummon(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for _, tt := range []struct {
		boss, minion int32
		actNo        int
		low, top     int // 一次召喚的數量，照 l1j-tw 是「最少」加上 0～「最多-1」
	}{
		{45601, 45161, 4, 2, 3}, // 死亡騎士：史巴托
		{45499, 45290, 4, 2, 3}, // 吸血鬼：蝙蝠
		{45573, 45107, 4, 2, 3}, // 巴風特：骷髏
		{46053, 45722, 1, 2, 3}, // 惡靈：惡靈召喚物
		{46047, 45191, 1, 2, 4}, // 黑暗妖精將軍：黑暗妖精盜賊
	} {
		sk := w.deps.MobSkills.Get(tt.boss)
		found := false
		for _, s := range sk {
			if s.ActNo == tt.actNo {
				found = s.Type == 3 && s.SummonID == tt.minion && s.TriggerRandom == 100 && s.TriggerCount == 1 &&
					s.SummonMin == tt.low && s.SummonMax == tt.top
			}
		}
		if !found {
			t.Errorf("%d 沒有開戰召喚 %d", tt.boss, tt.minion)
			continue
		}
		boss, summoned := fightBoss(t, w, p, tt.boss, 50, 1500) // 5 分鐘
		if boss.MobSkillUseCounts[tt.actNo] != 1 || summoned[tt.minion] < tt.low {
			t.Errorf("%s 開戰召喚用了 %d 次，召出 %v", boss.Name, boss.MobSkillUseCounts[tt.actNo], summoned)
		}
		w.deps.World.RemoveNpc(boss.ID)
	}

	// 黑暗妖精將軍要血量剩一半才召喚
	boss, summoned := fightBoss(t, w, p, 46047, 51, 300)
	if len(summoned) != 0 {
		t.Errorf("%s 血量還有 51%% 就召喚了 %v", boss.Name, summoned)
	}
	w.deps.World.RemoveNpc(boss.ID)
}

// 惡魔會召喚 9 種怪物，每種最多 3 次，而且每次之間至少隔 10 秒。
func TestDemonSummonsAreLimited(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	const seconds = 600
	boss, summoned := fightBoss(t, w, p, 45649, 100, seconds*5)
	defer w.deps.World.RemoveNpc(boss.ID)
	total := 0
	for actNo := 3; actNo <= 11; actNo++ {
		n := boss.MobSkillUseCounts[actNo]
		if total += n; n > 3 {
			t.Errorf("第 %d 組召喚了 %d 次", actNo, n)
		}
	}
	if total < 9 || total > seconds/10 {
		t.Errorf("10 分鐘召喚 %d 次", total)
	}
	if len(summoned) < 6 {
		t.Errorf("只召出 %v", summoned)
	}
	for id, n := range summoned {
		if n < 2 || n > 9 {
			t.Errorf("%d 召出 %d 隻", id, n)
		}
	}
}
