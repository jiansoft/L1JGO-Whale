package main

import (
	"testing"
	"time"
)

func TestShunsUnbeatableBoss(t *testing.T) {
	now := time.Now()
	b := fighter(t, 11, 140)
	b.onTerrain(t)
	b.mapID, b.at, b.mode = 0, point{32600, 32942}, modeFree
	kurt := b.crew.book.foe("$273 $274", 10637, 0, 72) // 伺服器送來的名稱與外型
	if kurt == nil || kurt.NpcID != 45600 {
		t.Fatal("認不出說話之島的頭目克特")
	}
	boss := actor{name: "克特", at: point{32608, 32942}, monster: true, foe: kurt}
	b.actors[900] = boss
	b.target = 901
	pkt, _, ok := b.shun(now)
	if !ok || pkt == nil || b.target != 0 {
		t.Fatal("看到 72 級的頭目應該馬上離開")
	}
	if b.at.distance(boss.at) <= 8 {
		t.Errorf("應該離頭目越來越遠，現在在 %v", b.at)
	}
	mate := point{32625, 32942} // 沒看到頭目的隊友也知道不要去
	if !b.crew.dangerous(0, mate, 11, now) || b.crew.dangerous(0, mate, 11, now.Add(2*dangerFor)) {
		t.Error("頭目附近應該暫時列為危險的地方")
	}
	if b.crew.dangerous(0, mate, 60, now) {
		t.Error("等級夠高的不用躲")
	}
	b.shun(now)
	if n := len(b.crew.dangers); n != 1 {
		t.Errorf("同一隻頭目只要記一次，現在有 %d 筆", n)
	}

	b.mode = modeFollow
	if _, _, ok := b.shun(now); ok {
		t.Error("跟著主人時不可以自己跑掉")
	}
	b.mode, b.level = modeFree, 60
	if _, _, ok := b.shun(now); ok {
		t.Error("等級差不多時不用躲")
	}
}

func TestAvoidsSpellThatFellsInOneHit(t *testing.T) {
	b := fighter(t, 6, 85)
	b.onTerrain(t)
	elder := b.crew.book.foeNames["長者"][0] // 長者：平常不痛，偶爾放一次極道落雷
	if hurt := b.jolt(elder); hurt < 60 || hurt > 110 {
		t.Fatalf("長者的魔法平均應該是 80 上下，算出 %.0f", hurt)
	}
	group := []actor{{monster: true, foe: elder, hp: 100}}
	if b.survives(group, 850, 9) {
		t.Error("85 滴血挨一下就倒，隊友再多也不該去打")
	}
	b.maxHP = 300
	if b.felled(group, 300) {
		t.Error("300 滴血不會被一次打倒")
	}
}

func TestStepsAwayFromOneHitKiller(t *testing.T) {
	now := time.Now()
	b := fighter(t, 6, 85)
	b.onTerrain(t)
	b.mapID, b.at, b.mode = 0, point{32600, 32942}, modeFree
	elder := b.crew.book.foeNames["長者"][0]
	b.actors[900] = actor{name: "長者", at: point{32606, 32942}, monster: true, foe: elder, hp: 100}
	if pkt, _, ok := b.shun(now); !ok || pkt == nil {
		t.Fatal("85 滴血看到長者走近，應該先走開")
	}
	if len(b.crew.dangers) != 0 {
		t.Error("長者到處都有，不用叫大家避開整個地方")
	}
	b.maxHP, b.hp = 200, 200
	if _, _, ok := b.shun(now); ok {
		t.Error("挨得起的時候不用躲")
	}
}
