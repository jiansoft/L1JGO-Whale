package main

import (
	"strconv"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/expcalc"
	"github.com/l1jgo/server/internal/net/packet"
)

// fallen 是倒下過、錢夠找回經驗的 49 級騎士，站在銀騎士村的贖罪的神女旁邊。
func fallen(t *testing.T) (b *companion, cost int32) {
	t.Helper()
	b = fighter(t, 49, 700)
	b.onTerrain(t)
	b.mode, b.veteran, b.mapID, b.at = modeFree, true, 4, point{33150, 33350}
	b.crew.cfg.goal = 50
	cost = int32(expcalc.ResExpCost(49, 0))
	b.give(t, 930, adenaID, cost+reclaimKeep, "")
	b.give(t, 931, healPotionID, 20, " (20)")
	s := b.crew.book.helpers[70801][0]
	b.actors[960] = actor{at: s.at, name: s.nameID}
	return b, cost
}

func message(code uint16) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_MESSAGE_CODE)
	w.WriteH(code)
	w.WriteC(0)
	return w.Bytes()
}

// 倒下過的高手走去找贖罪的神女，付錢拿回一部分經驗；沒有得找回就不再問，下次倒下了才去。
func TestPaysToReclaimExp(t *testing.T) {
	now := time.Now()
	b, cost := fallen(t)
	pkt, _, ok := b.errands(now)
	if !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_DIALOG {
		t.Fatal("先和神女說話")
	}
	if r := b.queued(t); r.ReadD() != 960 || r.ReadS() != "exp" {
		t.Error("要請神女找回經驗")
	}
	if _, _, ok := b.reclaim(now.Add(time.Second)); !ok {
		t.Error("等神女回答")
	}
	b.exp, b.expFrom, b.expSince = 30_000_000, 29_000_000, now.Add(-time.Hour)
	b.observe(askPacket(askReclaim, strconv.Itoa(int(cost))))
	if !answered(t, b) || !b.penance.absolved {
		t.Fatal("付得起，要答應")
	}
	b.gainExp(30_700_000)
	if b.expFrom != 29_700_000 {
		t.Errorf("找回來的經驗不算練功的速度，上線時的經驗應該跟著加，卻是 %d", b.expFrom)
	}
	b.harvestExp, b.harvestAt = 30_000_000, time.Now().Add(-time.Second)
	b.trip = journey{}
	b.noteHarvest(time.Now())
	if len(b.crew.harvests)+len(b.crew.feats) != 0 {
		t.Error("也不要當成在這裡練功練得很快")
	}
	if _, _, ok := b.reclaim(now); ok {
		t.Error("找回來了，不用再去")
	}

	b.learnDeath(now)
	if _, _, ok := b.reclaim(now); !ok {
		t.Error("又倒下了，再去一次")
	}
	b.observe(message(msgNoReclaim))
	if _, _, ok := b.reclaim(now); ok || !b.penance.at.IsZero() {
		t.Error("沒有得找回，不要再問")
	}
}

// 等級太低、錢或水不夠、快攻城了都不去；付不起聽到的價錢時記下來，存夠了再去。
func TestReclaimsOnlyWhenItPays(t *testing.T) {
	now := time.Now()
	for _, tt := range []struct {
		name string
		bad  func(b *companion)
	}{
		{"等級太低", func(b *companion) { b.level = strongFrom - 1 }},
		{"付完沒錢買水", func(b *companion) { b.give(t, 930, adenaID, -1, "") }},
		{"先存錢買裝備", func(b *companion) { b.desire = ambition{item: 41, price: 1000} }},
		{"沒有水", func(b *companion) { b.lose(931) }},
		{"快攻城了", func(b *companion) {
			b.clan = "甲盟"
			b.crew.war.crown(kent, b.clan, now.Add(time.Hour))
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b, _ := fallen(t)
			b.trip = journey{why: whyReclaim}
			tt.bad(b)
			if _, _, ok := b.reclaim(now); ok || b.trip.why != "" {
				t.Error("不該去")
			}
		})
	}

	b, cost := fallen(t)
	b.reclaim(now)
	b.observe(askPacket(askReclaim, strconv.Itoa(int(cost)*2))) // 正義值是負的
	if answered(t, b) || b.penance.absolved {
		t.Error("付不起兩倍的錢")
	}
	if _, _, ok := b.reclaim(now); ok {
		t.Error("還沒存夠，不要一直去問")
	}
	b.give(t, 930, adenaID, cost, "")
	if _, _, ok := b.reclaim(now); !ok {
		t.Error("存夠兩倍了")
	}
	b.observe(askPacket(askReclaim, "看不懂"))
	if answered(t, b) || !b.penance.next.After(now) {
		t.Error("看不懂價錢時先不付，晚一點再問")
	}
}

// 沒有人回答、找不到路時，隔一陣子再去；離得遠時走過去。
func TestWalksToTheConfessor(t *testing.T) {
	now := time.Now()
	b, _ := fallen(t)
	b.reclaim(now)
	if _, _, ok := b.reclaim(now.Add(choreWait + time.Second)); ok || !b.penance.next.Equal(now.Add(choreWait+time.Second+reclaimRest)) {
		t.Error("沒有回答，十分鐘後再來")
	}

	b, _ = fallen(t)
	clear(b.actors)
	b.at = point{33140, 33355}
	if pkt, _, ok := b.reclaim(now); !ok || pkt == nil || b.trip.why != whyReclaim || !b.trip.apart || b.trip.at != b.crew.book.helpers[70801][0].at {
		t.Fatalf("要走去村裡的神女那裡，卻是 %q %v", b.trip.why, b.trip.at)
	}
	b.trip.by = now.Add(-time.Second)
	if _, _, ok := b.reclaim(now); ok || !b.penance.next.After(now) {
		t.Error("走不到時晚一點再去")
	}

	b, _ = fallen(t)
	clear(b.actors)
	for _, id := range confessors {
		for _, s := range b.crew.book.helpers[id] {
			b.noWay[s.place] = now.Add(time.Hour)
		}
	}
	if _, _, ok := b.reclaim(now); ok || !b.penance.next.After(now) {
		t.Error("每一個都去不了")
	}
	b.penance.next = time.Time{}
	b.noWay = map[place]time.Time{}
	b.at = b.crew.book.helpers[70801][0].at.step(0)
	if _, _, ok := b.reclaim(now); b.noWay[b.crew.book.helpers[70801][0].place].IsZero() {
		t.Error("神女不在那裡，先記下來去別的地方", ok)
	}
}
