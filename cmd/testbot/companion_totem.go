package main

import (
	"fmt"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 圖騰：燃柳村外的萊拉收購妖魔身上的圖騰。先接她的委託，之後自己一個人打倒那一帶的妖魔才會掉，
// 存夠了再拿去換錢。
// ============================================================

const (
	lyraNPC   = 70811
	lyraReach = 60               // 離她幾格以內才去
	lyraWorth = 300              // 圖騰值這麼多錢才跑一趟
	lyraEvery = 10 * time.Minute // 去過之後多久再去
	whyLyra   = "去找萊拉"
)

// totems 是萊拉收購的價錢。
var totems = map[int32]int32{40131: 50, 40132: 100, 40133: 50, 40134: 30, 40135: 200}

// totemist 是和萊拉有關的狀態。
type totemist struct {
	contracted bool // 這次上線確認過接了委託
	nextLyra   time.Time
}

// totemWorth 是身上的圖騰值多少錢。
func (b *companion) totemWorth() int32 {
	total := int32(0)
	for _, it := range b.bag {
		if it.info != nil {
			total += totems[it.info.ItemID] * max(it.count, 1)
		}
	}
	return total
}

// lyra 在附近時去接萊拉的委託，或把圖騰賣給她；ok 是 false 代表現在不用。
func (b *companion) lyra(now time.Time) (*packet.Writer, time.Duration, bool) {
	if b.trip.why != whyLyra && now.Before(b.nextLyra) || b.elite() || !b.squadding() || len(b.attackers(now)) > 0 {
		return nil, 0, false
	}
	reach := int32(lyraReach)
	if b.teamed() { // 不要離隊太遠
		reach = shopRange
	}
	s, found := b.standNear(lyraNPC, now)
	if !found || b.at.distance(s.at) > reach || b.contracted && b.totemWorth() < lyraWorth {
		if b.trip.why == whyLyra {
			b.trip = journey{}
		}
		b.nextLyra = now.Add(jitter(time.Minute))
		return nil, 0, false
	}
	id, pkt, wait, ok := b.visit(lyraNPC, whyLyra, now)
	if id == 0 {
		return pkt, wait, ok
	}
	b.nextLyra = now.Add(jitter(lyraEvery))
	return talkTo(id), 3 * time.Second, true
}

// onLyra 回答萊拉：還沒接委託就先接，身上有圖騰就全部賣給她，委託繼續；不是她的對話時是 false。
func (b *companion) onLyra(npc int32, page string) bool {
	switch page {
	case "lyraEv1":
		b.later(jitter(time.Second), npcAction(npc, "contract1"))
	case "lyraev2", "lyraEv3":
		b.contracted = true
		if worth := b.totemWorth(); worth > 0 {
			fmt.Printf("◈ %s 把 %d 元的圖騰賣給萊拉\n", b.charName, worth)
			b.later(jitter(time.Second), npcAction(npc, "contract1yes"))
		}
	default:
		return false
	}
	return true
}
