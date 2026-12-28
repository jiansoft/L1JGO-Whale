package main

import (
	"slices"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 吃東西：飽食度一開始是 40，倒下後又回到 40，不會自己增加，也不會隨時間減少；3 以下時完全不會自然回血回魔。
// 每個村莊的商人都賣肉，一塊一元補 10 點，所以到了商人旁邊就買齊，一路吃到 100%。
// ============================================================

const (
	eventFood = 11    // 飽食度變了
	foodFull  = 225   // 這樣是 100%
	meatID    = 40056 // 肉
	biteEvery = time.Second
	pickyFor  = 10 * time.Second // 吃了卻沒有變飽的，隔多久再試
)

// meal 是上一口吃了哪一疊、吃之前的飽食度。
type meal struct {
	id, food int32
	until    time.Time
}

// hungry 判斷是不是還沒吃飽。
func (b *companion) hungry() bool { return b.food < foodFull }

// filling 是吃一份補多少飽食度，和伺服器的算法一樣；不是食物時是 0。
func filling(info *data.ItemInfo) int32 {
	if info == nil || info.ItemType != "food" {
		return 0
	}
	if n := int32(info.FoodVolume / 10); n > 0 {
		return n
	}
	return 5
}

// appetite 是還要買幾塊肉才吃得飽，背包裡的食物先算進去；不能重到超過負重的一半，剩下的下次再買。
func (b *companion) appetite(meat *data.ItemInfo) int32 {
	left := foodFull - b.food
	for _, it := range b.bag {
		left -= max(it.count, 1) * filling(it.info)
	}
	bite := filling(meat)
	return min((max(left, 0)+bite-1)/bite, b.countIn(loadNoRegen-1-int(b.load), meat.Weight))
}

// eat 沒有怪物在打自己時吃一口，一面走路一面吃，直到吃飽為止。替主人買的不吃。
func (b *companion) eat(now time.Time) *packet.Writer {
	if !b.hungry() || now.Before(b.nextBite) || now.Before(b.fleeUntil) || len(b.attackers(now)) > 0 {
		return nil
	}
	i := slices.IndexFunc(b.bag, func(it bagItem) bool {
		useless := it.id == b.meal.id && b.food == b.meal.food && now.Before(b.meal.until)
		return filling(it.info) > 0 && it.info.ItemID != b.errand.item && !useless
	})
	if i < 0 {
		return nil
	}
	b.nextBite, b.meal = now.Add(biteEvery), meal{b.bag[i].id, b.food, now.Add(pickyFor)}
	return useItem(b.bag[i].id)
}
