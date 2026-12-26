package main

import (
	"cmp"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 讓路：隊員站在小屋門口或窄路上，隊長就走不出來；隊長不動，隊員也一直等，全隊會卡在那裡。
// 走不出來的人告訴大家，擋在路上的人先走到寬一點的地方等他。
// ============================================================

const (
	roomy     = 40               // 走得到這麼多格才算沒有被圍住
	hemAfter  = 5 * time.Second  // 站著不動這麼久才檢查
	hemEvery  = 2 * time.Second  // 隔多久檢查一次，也是隔多久看一次有沒有擋到人
	clearance = 8                // 讓路時要離他幾步
	asideNear = 10               // 幾格內有人走不出來，才檢查自己是不是擋到了
	asideFor  = 15 * time.Second // 讓開以後多久內不要走回去
	hemMost   = time.Minute      // 等這麼久還是出不來，就用卷軸離開
	asideMost = 3                // 最多替最近的幾個人想辦法；人擠人的時候大家都走不出去，讓也沒有用
)

// spread 是從 from 開始走得到的格子和各要幾步，最多找 most 格；taken 是有人站著的地方。
func (b *companion) spread(from point, most int, taken map[point]bool) map[point]int {
	open := b.opening(point{}, taken)
	steps, queue := map[point]int{from: 0}, []point{from}
	for len(queue) > 0 && len(steps) < most {
		at := queue[0]
		queue = queue[1:]
		for h := range byte(8) {
			to := at.step(h)
			if _, seen := steps[to]; !seen && open(at, h) {
				steps[to] = steps[at] + 1
				queue = append(queue, to)
			}
		}
	}
	return steps
}

// checkHemmed 檢查自己是不是被旁邊的人圍住，走不出去。
func (b *companion) checkHemmed(now time.Time) {
	if b.at != b.stillAt || b.target != 0 || b.stillSince.IsZero() {
		b.stillAt, b.stillSince, b.hemmed = b.at, now, false
		return
	}
	if now.Sub(b.stillSince) < hemAfter || now.Before(b.nextHem) || b.crew.maps.GetInfo(b.mapID) == nil {
		return
	}
	b.nextHem = now.Add(hemEvery)
	b.hemmed = len(b.spread(b.at, roomy, b.occupied())) < roomy && len(b.spread(b.at, roomy, nil)) >= roomy
}

// giveWay 在旁邊有人走不出來時讓開；ok 是 false 代表沒有擋到人。
func (b *companion) giveWay(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if len(b.attackers(now)) > 0 {
		return nil, 0, false
	}
	if b.hemmed && now.Sub(b.stillSince) > hemMost && now.After(b.nextVanish) {
		if pkt := b.vanish(); pkt != nil {
			b.nextVanish = now.Add(hemMost)
			return pkt, 2 * time.Second, true
		}
	}
	aside := now.Before(b.asideTill)
	if !aside && now.Sub(b.stillSince) < hemAfter { // 自己也在走，不是擋路的人
		return nil, 0, false
	}
	var mates map[string]post
	if !now.Before(b.nextAside) { // 沒有擋到人的話，過一會再看就好；要走好幾步才讓得開時會一直看到讓開為止
		mates, b.nextAside = b.mates(asideNear), now.Add(hemEvery)
	}
	var stuck []point             // 走不出來，而且自己離他很近的人
	var mine, reach map[point]int // 自己走得到的地方，不管有沒有人站著、只算沒有人的
	for name, p := range mates {
		if !p.hemmed {
			continue
		}
		if mine == nil {
			mine = b.spread(b.at, roomy*10, nil)
		}
		if far, near := mine[p.at]; near && far < clearance {
			stuck = append(stuck, p.at)
		} else if name == b.captain { // 在外面等他出來，不要又走進去
			b.asideTill = now.Add(asideFor)
		}
	}
	slices.SortFunc(stuck, func(p, q point) int {
		return cmp.Or(cmp.Compare(mine[p], mine[q]), cmp.Compare(p.x, q.x), cmp.Compare(p.y, q.y))
	})
	for _, at := range stuck[:min(len(stuck), asideMost)] {
		if reach == nil {
			reach = b.spread(b.at, roomy*10, b.occupied())
		}
		steps := b.spread(at, roomy*10, nil)
		goal, least := point{}, 0
		for at, n := range reach {
			if steps[at] >= clearance && (least == 0 || n < least) {
				goal, least = at, n
			}
		}
		if least == 0 {
			continue // 自己也被擋住了，等外面的人先走
		}
		if pkt, wait, ok = b.walk(goal, 0); ok {
			b.asideTill, b.nextAside = now.Add(asideFor), now
			return pkt, wait, true
		}
	}
	if p, ok := b.captainPost(now); ok && now.Before(b.asideTill) && p.mapID == b.mapID && b.at.distance(p.at) <= squadLag {
		pkt, wait = b.idle(now)
		return pkt, wait, true
	}
	b.asideTill = time.Time{}
	return nil, 0, false
}
