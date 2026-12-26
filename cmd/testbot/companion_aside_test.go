package main

import (
	"testing"
	"time"
)

// hut 是銀騎士村莊的一間小屋，隊長在最裡面，隊員站在出口上。
func hut(t *testing.T) (captain, archer *companion, plug []point) {
	t.Helper()
	captain, archer = squadOf(t)
	captain.onTerrain(t)
	for _, b := range []*companion{captain, archer} {
		b.mapID, b.camp = 4, 0
	}
	captain.at, archer.at = point{33098, 33395}, point{33096, 33395}
	return captain, archer, []point{{33096, 33394}, {33096, 33396}}
}

// stand 讓 at 站著一個別的玩家。
func (b *companion) stand(id int32, at point) {
	b.actors[id] = actor{at: at, player: true, name: "路人"}
}

func TestSquadUnplugsTheDoor(t *testing.T) {
	captain, archer, plug := hut(t)
	now := time.Now()
	for i, at := range plug {
		captain.stand(int32(7000+i), at)
		archer.stand(int32(7000+i), at)
	}
	captain.stand(7010, archer.at)
	archer.stand(7011, captain.at)
	tell := func() {
		captain.report(now)
		archer.report(now)
	}
	tell()
	archer.march(now)
	if captain.hemmed {
		t.Fatal("剛停下來還不算被圍住")
	}
	for end := now.Add(hemAfter + time.Second); now.Before(end); now = now.Add(600 * time.Millisecond) { // 還沒有人被圍住時也一直在看
		archer.giveWay(now)
		archer.report(now)
	}
	tell()
	if !captain.hemmed {
		t.Fatal("三個人堵在門口，隊長應該知道自己走不出去")
	}
	for range 10 {
		now = now.Add(600 * time.Millisecond)
		tell()
		if !captain.hemmed {
			break
		}
		archer.giveWay(now)
		captain.stand(7010, archer.at)
	}
	if captain.hemmed {
		t.Fatalf("隊員讓到 %v 了，隊長應該走得出去", archer.at)
	}
	waiting := archer.at
	if _, _, ok := archer.giveWay(now); !ok || archer.at != waiting {
		t.Errorf("應該在外面等隊長出來，不要又走進去，卻走到 %v", archer.at)
	}
	now = now.Add(asideFor + time.Second)
	archer.report(now)
	if _, _, ok := archer.giveWay(now); ok {
		t.Error("沒有人被圍住了，回去做平常的事")
	}
}

func TestHemmedUsesScrollWhenNobodyMoves(t *testing.T) {
	captain, archer, plug := hut(t)
	captain.stand(7010, archer.at)
	for i, at := range plug {
		captain.stand(int32(7000+i), at)
	}
	captain.give(t, 960, homeScrollID, 1, "")
	now := time.Now()
	captain.report(now)
	now = now.Add(hemMost / 2)
	captain.report(now)
	if pkt, _, _ := captain.giveWay(now); pkt != nil {
		t.Error("先等別人讓開，不要急著用卷軸")
	}
	now = now.Add(hemMost)
	captain.report(now)
	if pkt, _, ok := captain.giveWay(now); !ok || pkt == nil {
		t.Error("等很久都沒有人讓開，應該用卷軸離開")
	}
}

func TestNotHemmedInTheOpen(t *testing.T) {
	captain, _, _ := hut(t)
	captain.at = point{33080, 33392}
	now := time.Now()
	captain.report(now)
	captain.report(now.Add(hemMost))
	if captain.hemmed {
		t.Error("旁邊沒有人，不是被圍住")
	}
}
