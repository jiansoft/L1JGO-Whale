package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 召喚術的等級與戒指限制；特殊召喚不能和其他寵物共存；馴服的召喚獸被解散時變回野怪。
func TestSummonRingRulesAndLiberation(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	ss := w.deps.Summon.(*SummonSystem)
	skill := w.deps.Skills.Get(51)
	if skill == nil {
		t.Fatal("技能表沒有召喚術")
	}
	count := func() int { return len(w.deps.World.GetSummonsByOwner(p.CharID)) }
	summon := func(id int32) { ss.ExecuteSummonMonster(p.Session, p, skill, id); w.drain() }

	p.Level, p.Cha = 20, 30
	summon(0)
	if count() != 0 {
		t.Fatal("28 級以下不能召喚")
	}
	ring := give(t, w.deps, p, 20284, 1)
	p.Equip.Set(world.SlotRing1, ring)
	ring.Equipped = true
	p.Level = 30
	summon(99999) // 戒指表沒有這個編號
	summon(271)   // 需要 60 級
	if count() != 0 {
		t.Fatal("戒指召喚：編號不存在或等級不足都不能召喚")
	}

	// 特殊召喚：身邊已有召喚獸時不行
	p.Level = 80
	summon(7)
	if count() == 0 {
		t.Fatal("戒指召喚應成功")
	}
	n := count()
	summon(18)
	if count() != n {
		t.Fatal("已有召喚獸時不能叫出特殊召喚")
	}

	// 地圖不允許召喚
	if info := w.deps.MapData.GetInfo(p.MapID); info != nil {
		allow := info.RecallPets
		info.RecallPets = false
		summon(7)
		info.RecallPets = allow
		if count() != n {
			t.Fatal("禁止召喚的地圖不應召喚")
		}
	}

	// 馴服的召喚獸解散後變回怪物；一般召喚獸直接消失
	before := len(w.deps.World.NpcList())
	for i, sum := range w.deps.World.GetSummonsByOwner(p.CharID) {
		sum.Tamed = i == 0
		ss.DismissSummon(sum, p)
	}
	w.drain()
	if count() != 0 || len(w.deps.World.NpcList()) != before+1 {
		t.Fatalf("解散後：召喚獸 %d 隻，NPC %d → %d", count(), before, len(w.deps.World.NpcList()))
	}
}
