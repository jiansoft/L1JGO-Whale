package main

import (
	"cmp"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 受詛咒的裝備：打到的裝備還沒鑑定，穿上去才知道受了詛咒，之後就脫不下來，更好的再多也換不上，只會越背越重。
// 所以穿上之前先鑑定；已經穿著的用卷軸解除。兩種卷軸每個村莊都買得到，一張五十元與一百元。
// ============================================================

const (
	uncurseID    = 40119 // 解除咀咒的卷軸，只對穿著的有效
	appraiseID   = 40126 // 鑑定卷軸
	identifyID   = 40098 // 象牙塔鑑定卷軸
	appraiseGold = 1000  // 有這麼多錢才買鑑定卷軸

	uncurseFor  = time.Minute     // 解除之後隔多久再看
	appraiseFor = 3 * time.Second // 鑑定之後等伺服器回答

	cursedShield = 128 // 想換雙手武器，盾牌卻受了詛咒
	cursedWeapon = 129 // 想換盾牌，雙手武器卻受了詛咒
	cursedNotice = 150 // 你無法這樣做，這個物品已經被詛咒了

	cursedBless  = 2
	unknownBless = 3   // 還沒鑑定
	sealedBless  = 128 // 封印的再加這麼多
)

// hexed 判斷身上是不是穿著受詛咒的裝備：還沒鑑定的看不出來，要換的時候伺服器才會說。
func (b *companion) hexed() bool {
	return b.jinxed || slices.ContainsFunc(b.bag, func(it bagItem) bool { return it.equipped && it.bless%sealedBless == cursedBless })
}

// dubious 判斷身上是不是穿著看不出有沒有受詛咒、也還沒解除過的裝備。
func (b *companion) dubious() bool {
	return slices.ContainsFunc(b.bag, func(it bagItem) bool {
		return it.equipped && it.bless%sealedBless == unknownBless && !b.cleansed[it.id]
	})
}

// uncurse 用卷軸解除穿著的裝備的詛咒，接著馬上再換一次裝備。看不出來的也先解除一次：受詛咒的武器打得比較輕。
func (b *companion) uncurse(now time.Time) *packet.Writer {
	scroll := b.find(uncurseID)
	if scroll == 0 || now.Before(b.nextUncurse) || !b.hexed() && !b.dubious() {
		return nil
	}
	b.jinxed, b.nextUncurse = false, now.Add(uncurseFor)
	clear(b.tried)
	for _, it := range b.bag {
		if it.equipped {
			b.cleansed[it.id] = true
		}
	}
	return useItem(scroll)
}

// appraise 在穿上背包裡第 i 件之前先鑑定；已經知道是什麼，或沒有鑑定卷軸時是 nil。
func (b *companion) appraise(i int, now time.Time) *packet.Writer {
	it, scroll := b.bag[i], cmp.Or(b.find(identifyID), b.find(appraiseID))
	if it.bless%sealedBless != unknownBless || scroll == 0 {
		return nil
	}
	b.tried[it.id] = now.Add(appraiseFor)
	w := useItem(scroll)
	w.WriteD(it.id)
	return w
}

// recolor 更新一件道具的祝福狀態：鑑定出來了，或解除了詛咒，都算是另一種道具。
func (b *companion) recolor(id int32, bless byte) {
	if i := slices.IndexFunc(b.bag, func(it bagItem) bool { return it.id == id }); i >= 0 {
		b.bag[i].bless = bless
		b.bag[i].recognize(b.crew.book)
	}
}
