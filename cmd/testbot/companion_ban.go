package main

import (
	"fmt"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// ============================================================
// 不准拿的武器：伺服器主人規定機器人都不能用末日刀，兩個騎士團也不能用直接給的武器和防具，要自己打或買。
// 身上有的先換成別把，再丟進垃圾桶；之後打到、撿到的也一樣。沒有別把可換的先空手去買，見 aspire。
// ============================================================

const (
	doomBladeID  = 60
	renounceNext = 3 * time.Second // 換武器或丟掉之後，隔多久再看有沒有成功
	grantGrade   = 10              // 直接給兩個騎士團的武器與手套都是 +10
)

// forbidden 判斷是不是不准拿的武器。
func forbidden(info *data.ItemInfo) bool { return info != nil && info.ItemID == doomBladeID }

// givenArmor 是建立兩個騎士團時直接給的防具與飾品；怪物不會掉，一般商店也沒有賣。
var givenArmor = map[int32]bool{
	20365: true, 20461: true, 220170: true, 220185: true, 310114: true, 320033: true, 320037: true, 320041: true, 341017: true, 400051: true,
	401007: true, 402007: true, 402021: true, 402024: true, 403004: true, 403009: true, 403014: true, 404006: true, 404008: true, 404054: true,
	404055: true, 404060: true, 404061: true, 404066: true, 404067: true, 404189: true, 404199: true, 404209: true, 404239: true, 600233: true,
	600236: true, 600239: true, 600365: true, 600384: true, 600437: true,
}

// banned 判斷這件是不是要丟掉的裝備：末日刀，還有建立兩個騎士團時直接給的 +10 武器與防具。
// 自己買或打來的只強化到安定值，不會到 +10；主人親手給的不算。
func (b *companion) banned(it bagItem) bool {
	if forbidden(it.info) || !b.elite() || it.gift || it.info == nil {
		return forbidden(it.info)
	}
	// 賽尼斯手套與反王手套各有兩種，名稱和圖示都一樣，分不出是哪一種，所以防具也看強化值
	return givenArmor[it.info.ItemID] || it.info.Category != data.CategoryEtcItem && it.enchant >= grantGrade
}

// strip 是脫下來的先後，大的先：先換武器，再由外往內脫斗篷、盔甲、內衣，不然脫不下來。
func strip(it bagItem) int {
	switch {
	case !it.equipped:
		return 0
	case it.info.Category == data.CategoryWeapon:
		return 4
	}
	switch slotOf(it.info) {
	case world.SlotCloak:
		return 3
	case world.SlotArmor:
		return 2
	}
	return 1
}

// renounce 丟掉不准拿的裝備：拿在手上的武器先換成最好的另一把，穿著的先脫；沒有要丟的時候是 nil。
func (b *companion) renounce(now time.Time) *packet.Writer {
	if now.Before(b.nextRenounce) {
		return nil
	}
	drop, best, most := -1, -1, 0.0
	for i, it := range b.bag {
		switch {
		case b.banned(it):
			if drop < 0 || strip(it) > strip(b.bag[drop]) {
				drop = i
			}
		case it.info != nil && it.info.Category == data.CategoryWeapon && usable(it.info, b.class, b.level):
			if f := b.force(it.info, it.enchant); f > most {
				best, most = i, f
			}
		}
	}
	if drop < 0 {
		return nil
	}
	b.nextRenounce = now.Add(renounceNext)
	it := b.bag[drop]
	if it.equipped {
		if i := b.covering(it.info); i >= 0 { // 外面還穿著別件，裡面的脫不下來
			return useItem(b.bag[i].id)
		}
		if best >= 0 && it.info.Category == data.CategoryWeapon {
			return useItem(b.bag[best].id)
		}
		return useItem(it.id) // 沒有別把或是防具，先放下來
	}
	fmt.Printf("🗑 %s「%s」丟掉 +%d %s\n", now.Format(time.TimeOnly), b.charName, it.enchant, it.info.Name)
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_DESTROY_ITEM)
	w.WriteD(it.id)
	w.WriteD(max(it.count, 1))
	return w
}

// covering 是蓋在這件外面、要先脫掉的那一件在背包的位置，沒有時是 -1。
func (b *companion) covering(info *data.ItemInfo) int {
	slot := slotOf(info)
	if slot != world.SlotTShirt && slot != world.SlotArmor {
		return -1
	}
	if i := b.wearing(world.SlotCloak); i >= 0 || slot == world.SlotArmor {
		return i
	}
	return b.wearing(world.SlotArmor)
}

// purging 判斷是不是還有要丟掉的裝備；丟完之前先不穿別的，不然新的斗篷會讓裡面的脫不下來。
func (b *companion) purging() bool { return slices.ContainsFunc(b.bag, b.banned) }
