package main

import (
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 保命：身上隨時要有一張回家的卷軸，血剩不到一成又還在挨打時，什麼都不管先用掉。
// 量過 40 分鐘裡倒下的 550 次，八成身上沒有卷軸，其中一半以上的人其實買得起：海音與肯特的商人離卷軸回來的地方
// 五十格，剛好超過平常逛街的範圍；出征途中一個人回到村裡的，則是什麼都不買就趕回去。
// ============================================================

const (
	bailBelow  = 10              // 血剩百分之幾以下就走
	bailSoon   = 2.0             // 照剛剛掉血的速度，幾秒內會倒下也走
	bailGap    = 24              // 離卷軸會送到的地方幾格以內就不用，怪物還是看得到
	bailRest   = 3 * time.Second // 隔多久再用一張：等伺服器把人送走
	leaveBelow = 30              // 逃跑時血剩百分之幾以下才用卷軸，不然先用走的
	leaveSoon  = 3.0             // 或是幾秒內會倒下
	vanishRest = 10 * time.Second

	scrollGold  = 160  // 有這麼多錢就先買一張回家的卷軸，稅算在內；倒下一次損失的經驗，要練半個多鐘頭
	scrollPair  = 500  // 有這麼多錢才一次買兩張
	scrollRich  = 1500 // 有這麼多錢就多帶幾張，分給旁邊沒有的人
	scrollWalk  = 120  // 沒有卷軸時願意走幾步去買
	scrollReach = 10   // 幾格內的人沒有卷軸就分他一張
)

// bare 判斷是不是沒有回家的卷軸、卻買得起。
func (b *companion) bare() bool {
	return b.squadding() && b.townScroll() == 0 && b.count(adenaID) >= scrollGold && !b.islanded()
}

// bailOut 血快沒了又還在掉時用卷軸脫身：這時候喝一瓶水，只補得回怪物的一下。
// 已經在卷軸會送到的地方時用了也沒用；剛復活時血也只有一成，但是沒有在挨打。
func (b *companion) bailOut(now time.Time) *packet.Writer {
	if b.hp*100 >= b.maxHP*bailBelow && !b.fading(bailSoon, now) || b.mode != modeFree && !b.offDuty || now.Before(b.nextBail) || b.storming() ||
		len(b.attackers(now)) == 0 && b.bled(now) == 0 || b.crew.book != nil && b.nearestTown().within(b.mapID, b.at, bailGap) {
		return nil
	}
	pkt := b.vanish()
	if pkt != nil {
		b.target, b.fleeUntil, b.nextBail, b.nextVanish = 0, time.Time{}, now.Add(bailRest), now.Add(vanishRest)
	}
	return pkt
}

// fading 判斷照剛剛掉血的速度，是不是 seconds 秒內就要倒下。
func (b *companion) fading(seconds float64, now time.Time) bool {
	lost := float64(b.bled(now))
	return lost > 0 && lost/bleedFor.Seconds()*seconds >= float64(b.hp)
}

// desperate 判斷逃跑時要不要用掉卷軸。用完沒有錢再買的人，倒下的機會是有卷軸的二十倍，所以血還夠時先用走的、邊走邊喝水；
// 高手倒下一次要練兩天才補得回來，照舊早點走。
func (b *companion) desperate(chasers int, now time.Time) bool {
	if b.level >= strongFrom || !b.squadding() {
		return b.hp*2 < b.maxHP || chasers > 3 || b.doomed(now)
	}
	return b.hp*100 < b.maxHP*leaveBelow || b.fading(leaveSoon, now)
}

// shareScroll 把多的一張卷軸放在腳邊，給附近沒有卷軸、又走得過來的人，不管是不是同一隊；沒有這樣的人，或自己只剩一張時是 nil。
func (b *companion) shareScroll(now time.Time) *packet.Writer {
	if b.count(homeScrollID) == 0 || b.count(homeScrollID)+b.count(ivoryHomeID) < 2 {
		return nil
	}
	for name, p := range b.nearby(scrollReach) {
		if p.stock[homeScrollID]+p.stock[ivoryHomeID] > 0 || p.hunted || p.hp <= 0 || !b.crew.lands.joined(b.crew.maps, b.mapID, b.at, p.at) {
			continue
		}
		if b.crew.leaveFor(name, place{b.mapID, b.at}, now) { // 別人已經留給他時，換下一個人
			return b.putDown(b.find(homeScrollID), 1)
		}
	}
	return nil
}

// inTown 判斷是不是就在回家的卷軸會送到的村莊裡。
func (b *companion) inTown() bool { return b.nearestTown().within(b.mapID, b.at, townNear) }
