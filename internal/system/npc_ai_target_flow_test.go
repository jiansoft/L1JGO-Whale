package system

import (
	"testing"
	"time"
)

// 主動怪挑最近的玩家；目標失效時改追仇恨次高的人；附近沒人就回出生點並清掉仇恨。
func TestMonsterTargetSelection(t *testing.T) {
	w := newFullWorld(t)
	ws := w.deps.World
	a := w.player(t, 1, "甲")
	w.inField(t, a)
	b := w.player(t, 2, "乙")
	ws.UpdatePosition(b.SessionID, a.X+4, a.Y, a.MapID, 0)
	step := func(n int) {
		for range n {
			w.npcAI.Update(200 * time.Millisecond)
		}
		w.drain()
	}

	mob := w.npc(t, 45005, a.X+1, a.Y)
	mob.Impl, mob.Agro, mob.HP, mob.MaxHP = "L1Monster", true, 1000, 1000
	step(1)
	if mob.AggroTarget != a.SessionID {
		t.Fatalf("主動怪應鎖定最近的甲，實際 %d", mob.AggroTarget)
	}

	// 甲倒下，仇恨表裡還有乙
	AddHate(mob, b.SessionID, 50)
	AddHate(mob, 999, 100) // 已離線的人
	a.Dead = true
	step(1)
	if mob.AggroTarget != b.SessionID {
		t.Fatalf("甲倒下後應改追乙，實際 %d", mob.AggroTarget)
	}

	// 隱身與 GM 不會被主動鎖定
	b.Invisible = true
	mob.AggroTarget, mob.HateList = 0, nil
	step(1)
	if mob.AggroTarget != 0 {
		t.Fatal("隱身的人不應被主動鎖定")
	}
	b.Invisible = false

	// 麻痺的怪物不行動
	mob.Paralyzed = true
	mob.AggroTarget = 0
	step(3)
	if mob.AggroTarget != 0 {
		t.Fatal("麻痺中不應索敵")
	}
	mob.Paralyzed = false

	// 附近沒人：回出生點、清掉仇恨
	far := w.npc(t, 45005, a.X+200, a.Y)
	far.Impl, far.Agro = "L1Monster", true
	far.SpawnX, far.SpawnY = far.X+3, far.Y
	AddHate(far, a.SessionID, 10)
	far.AggroTarget = a.SessionID
	step(1)
	if far.X != far.SpawnX || far.AggroTarget != 0 || len(far.HateList) != 0 {
		t.Fatalf("沒人時應回家：位置 %d 出生點 %d 目標 %d", far.X, far.SpawnX, far.AggroTarget)
	}
}

// 會走動的村民：遠離出生點會往回走，沒事就隨機走走。
func TestTownNpcRandomWalk(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	walker := w.npc(t, 45005, p.X+2, p.Y+2)
	walker.Impl, walker.MoveSpeed = "L1Npc", 640
	walker.SpawnX, walker.SpawnY = walker.X+20, walker.Y
	startX := walker.X
	for range 200 {
		w.npcAI.Update(200 * time.Millisecond)
	}
	w.drain()
	if walker.X <= startX {
		t.Fatalf("遠離出生點應往回走：%d → %d", startX, walker.X)
	}
	walker.SpawnX, walker.SpawnY = walker.X, walker.Y
	walker.WanderDist = 3
	for range 200 {
		w.npcAI.Update(200 * time.Millisecond)
	}
	if chebyshevDist(walker.X, walker.Y, walker.SpawnX, walker.SpawnY) > 9 { // 超過 8 格才往回走，所以停在第 9 格是正常的
		t.Fatal("隨機走動不應離出生點太遠")
	}
	dead := w.npc(t, 45005, p.X-2, p.Y)
	dead.Dead = true
	guard := w.npc(t, 45005, p.X-3, p.Y)
	guard.Impl = "L1Guard"
	w.npcAI.Update(200 * time.Millisecond)
}
