package main

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// 在燃柳村附近時去接萊拉的委託；存夠圖騰再去賣，委託繼續。
func TestSellsTotemsToLyra(t *testing.T) {
	b := growingCompanion(t, classKnight, 14)
	b.onTerrain(t)
	now := time.Now()
	b.mode, b.mapID = modeFree, 4
	b.crew.cfg.goal = 45
	b.at = point{33084, 33391}
	if _, _, ok := b.lyra(now); ok || !now.Before(b.nextLyra) {
		t.Fatal("在銀騎士村，太遠了")
	}
	lyra, ok := b.standNear(lyraNPC, now)
	if !ok {
		t.Fatal("地圖 4 上應該有萊拉")
	}
	b.at, b.nextLyra = camps[14].at, time.Time{}
	if _, _, ok := b.lyra(now); !ok || b.trip.why != whyLyra {
		t.Fatalf("在燃柳村要去找萊拉，正在 %q", b.trip.why)
	}
	b.at = point{lyra.at.x + 1, lyra.at.y}
	b.actors[970] = actor{at: lyra.at, name: lyra.nameID}
	pkt, _, ok := b.lyra(now)
	if !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_DIALOG {
		t.Fatal("要和萊拉說話")
	}
	page := func(name string) {
		w := packet.NewWriterWithOpcode(packet.S_OPCODE_HYPERTEXT)
		w.WriteD(970)
		w.WriteS(name)
		w.WriteD(0)
		b.observe(w.Bytes())
	}
	says := func(want string) {
		t.Helper()
		if r := b.queued(t); r.ReadD() != 970 || r.ReadS() != want {
			t.Errorf("要說 %s", want)
		}
	}
	page("lyraEv1")
	says("contract1")
	if page("lyraev2"); !b.contracted {
		t.Error("接好委託了")
	}

	b.nextLyra = time.Time{}
	b.give(t, 971, 40132, 2, " (2)")
	if _, _, ok := b.lyra(now); ok {
		t.Error("圖騰還不夠多，不用跑一趟")
	}
	b.nextLyra = time.Time{}
	b.give(t, 972, 40135, 1, "")
	if b.totemWorth() != 400 {
		t.Fatalf("圖騰值 %d 元", b.totemWorth())
	}
	if pkt, _, ok := b.lyra(now); !ok || pkt == nil {
		t.Fatal("夠多了，拿去賣")
	}
	page("lyraEv3")
	says("contract1yes")
	if b.onLyra(970, "別的頁面") {
		t.Error("不是萊拉的對話")
	}

	// 走到一半變成不用去了，不要繼續走
	b.nextLyra, b.trip = time.Time{}, journey{why: whyLyra}
	b.bag = nil
	if _, _, ok := b.lyra(now); ok || b.trip.why != "" {
		t.Error("沒有圖騰就不用去了")
	}
	b.nextLyra, b.mentor = time.Time{}, true
	if _, _, ok := b.lyra(now); ok {
		t.Error("高手不用賺這個錢")
	}
}
