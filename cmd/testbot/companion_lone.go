package main

import (
	"fmt"
	"hash/fnv"
	"time"
)

// ============================================================
// 自己練功：人多了以後，村莊附近到處都有人，不用每個人都編隊。一部分人這一陣子自己打，過一陣子再重抽。
// 去地下或很遠的野外時，怪物又多又強，還是整隊去；只有大陸上開闊的野外（camp.open），打得動的人可以自己去。
// ============================================================

const (
	loneFor      = time.Hour       // 多久重抽一次
	lonePatience = 5 * time.Minute // 自己練這麼久都沒有經驗，就去找隊伍
	loneWater    = 30              // 一個人出征前至少帶幾瓶水
	copeEvery    = 5 * time.Minute // 多久重算一次一個人打不打得動
	copePart     = 4               // 至少四分之一的區打得贏，才一個人去
)

// loner 判斷 name 這一陣子是不是自己練功。照名字與時段算，重新上線也一樣；每個人重抽的時間錯開，才不會一起散隊。
func (c *crew) loner(name string, now time.Time) bool {
	if c.cfg.lone <= 0 {
		return false
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	period := int64(loneFor / time.Second)
	turn := (now.Unix() + int64(h.Sum32())%period) / period
	h.Reset()
	_, _ = fmt.Fprint(h, turn, name) // 時段放前面，後面的名字會把它打散；放後面的話只差最後一個字，每次重抽的結果都相關
	return int(h.Sum32()%100) < c.cfg.lone
}

// hermit 判斷這一陣子是不是輪到 b 自己練。法師打幾隻魔力就用光了，剩下的時間都在等：
// 正式伺服器上 45 級以下的法師自己練，經驗只有跟隊伍時的四分之一到一半，所以都去編隊；其他職業差不多。
func (b *companion) hermit(now time.Time) bool {
	return (b.class != classWizard || b.level >= strongFrom) && b.crew.loner(b.charName, now)
}

// alone 判斷這一陣子是不是自己練功：輪到自己，而且一個人打得到怪。
// 正式伺服器上自己練的人經驗只有編隊的三分之一到一半，四分之三的時間在到處找怪，有人半小時都沒有收穫；
// 所以太久沒有經驗就去找隊伍，下次輪到再試。
func (b *companion) alone(now time.Time) bool {
	if !b.lone || b.exp > b.loneExp { // 剛輪到自己練，或剛有收穫
		b.loneAt = now
	}
	b.loneExp = b.exp
	if now.Sub(b.loneAt) >= lonePatience {
		b.sociable = now.Add(loneFor)
	}
	return b.hermit(now) && !now.Before(b.sociable) && (!camps[b.camp].open() || b.copes(now))
}

// copes 判斷一個人在出征的地方打不打得動，照自己的職業、武器和血量算。
// 弓箭手與法師在很多地方一隻都打不贏，自己去只會一直閒晃，要跟隊伍去。
func (b *companion) copes(now time.Time) bool {
	if b.crew.book == nil || b.maxHP == 0 || len(b.bag) == 0 {
		return false
	}
	home := camps[b.camp]
	if now.Before(b.nextCope) && b.copedIn == home.field {
		return b.coping
	}
	b.nextCope, b.copedIn = now.Add(copeEvery), home.field
	defer func(crowd float64, frail int32, softest int) { b.crowd, b.frail, b.softest = crowd, frail, softest }(b.crowd, b.frail, b.softest)
	b.crowd, b.frail, b.softest = 0, 0, b.mr // 沒有隊友
	all, fit := 0, 0
	for _, s := range b.crew.book.spots {
		if home.covers(s.mapID, s.at) {
			all++
			if b.worth(s, b.reward) > 0 {
				fit++
			}
		}
	}
	b.coping = fit > 0 && fit*copePart >= all
	return b.coping
}

// ration 是一個人出征前要帶幾瓶水：沒有隊友分擔，要多帶一點。錢不多的人買得起幾瓶就帶幾瓶。
func (b *companion) ration() int32 { return min(loneWater, b.stockUpTo()) }
