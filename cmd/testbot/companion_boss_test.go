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

// 長者的落雷兩次就能打倒血少的人，隊友再多也分擔不了：不去惹牠，也不去牠出沒的地方。
func TestAvoidsPainfulCasters(t *testing.T) {
	const elderID = 45215
	b, mate := squadOf(t)
	b.mapID, b.at, b.hp, b.maxHP, b.crowd = 0, point{32580, 32930}, 160, 160, 3
	elder := b.crew.book.foes[foeKey{"$19", 32, 0, 21}]
	if elder == nil || elder.NpcID != elderID {
		t.Fatalf("找不到說話之島的長者：%+v", elder)
	}
	if !b.deadly(elder) {
		t.Error("兩次魔法就會倒，應該避開")
	}
	lair := b.crew.book.spots[b.crew.book.spotAt[place{0, point{32600, 33120}}]]
	if v := b.worth(lair, b.reward); v != 0 {
		t.Errorf("長者出沒的地方不該去練功，卻值 %.2f", v)
	}
	b.wild(t, mobID, elderID, point{b.at.x + 5, b.at.y})
	if len(b.menaces()) != 1 {
		t.Error("看到長者應該讓開")
	}
	b.hp, b.maxHP = 400, 400
	if b.deadly(elder) {
		t.Error("血夠多，不用怕")
	}
	if b.frail = mate.maxHP; !b.deadly(elder) {
		t.Error("隊伍裡有人血少，也要避開")
	}
	b.mode, b.maxHP = modeFollow, 160
	if b.deadly(elder) {
		t.Error("跟著主人時，一次打不倒的就一起打")
	}
}
