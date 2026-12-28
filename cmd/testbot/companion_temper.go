package main

import (
	"slices"

	"github.com/l1jgo/server/internal/data"
)

// ============================================================
// 象牙塔裝備：每個村莊的旅人諮詢員都便宜賣專用的強化卷軸，強化到安全值都不會失敗。
// 店裡一張強化武器的卷軸要七萬五，這裡只要一千五：新手拿的象牙塔武器強化到 +6，比店裡賣的還好用。
// 免費領的斗篷和手套強化到 +4，各多四點防禦。
// ============================================================

const (
	ivoryArmorScrollID  = 49311 // 象牙塔對盔甲施法的卷軸
	ivoryWeaponScrollID = 49312 // 象牙塔對武器施法的卷軸

	temperKeep = 1000 // 買了卷軸還要多留多少錢買水
	temperMost = 4    // 一趟最多買幾張
	temperNear = 100  // 只是要買卷軸時，最多走幾格去找諮詢員
	gearFirst  = 2    // 正在存錢買的東西，划算程度有防具卷軸的這幾分之一就先等它
)

// ivoryScrolls 是兩種卷軸向旅人諮詢員買的按鈕與價錢。
var ivoryScrolls = map[int32]struct {
	action string
	price  int64
}{
	ivoryArmorScrollID:  {"3", 1000},
	ivoryWeaponScrollID: {"4", 1500},
}

// ivoryWeapons 與 ivoryArmors 是這兩種卷軸能強化的裝備，和伺服器的一樣。
var (
	ivoryWeapons = []int32{7, 35, 48, 73, 105, 120, 147, 156, 174, 175, 224}
	ivoryArmors  = []int32{20028, 20082, 20126, 20173, 20206, 20232, 21138, 21051, 21052, 21053, 21054, 21055, 21056, 21140, 21141}
)

// tempers 是 scrollID 能強化的裝備。
func tempers(scrollID int32) []int32 {
	switch scrollID {
	case ivoryWeaponScrollID:
		return ivoryWeapons
	case ivoryArmorScrollID:
		return ivoryArmors
	}
	return nil
}

// project 是最值得用這種卷軸強化的裝備。
type project struct {
	info    *data.ItemInfo // 沒有值得強化的時候是 nil
	id      int32          // 背包裡的編號；0 代表還沒有，可以向旅人諮詢員領
	enchant int
	each    int // 強化到安全值以後，平均每張卷軸強千分之幾
}

// left 是還要幾張卷軸才到安全值。
func (p project) left() int {
	if p.info == nil {
		return 0
	}
	return p.info.SafeEnchant - p.enchant
}

// temper 挑出最值得用這種卷軸強化的裝備：身上有的，或免費領得到的。一樣值得時先強化身上穿著的。
func (b *companion) temper(scrollID int32) (best project) {
	if b.crew.book == nil || !b.growing() || b.elite() || b.level < tutorBelow || b.level >= guideBelow {
		return project{}
	}
	worn := false
	consider := func(p project, equipped bool) {
		if p.left() <= 0 {
			return
		}
		p.each = b.gain(p.info, p.info.SafeEnchant) / p.left()
		if p.each >= worthPolish && (p.each > best.each || p.each == best.each && equipped && !worn) {
			best, worn = p, equipped
		}
	}
	allowed := tempers(scrollID)
	for _, it := range b.bag {
		if it.info != nil && !it.gift && slices.Contains(allowed, it.info.ItemID) {
			consider(project{info: it.info, id: it.id, enchant: it.enchant}, it.equipped)
		}
	}
	for _, id := range giftGear {
		if info := b.crew.book.items.Get(id); info != nil && slices.Contains(allowed, id) && !b.owns(info) {
			consider(project{info: info}, false)
		}
	}
	return best
}

// scrollsShort 是這種象牙塔卷軸還差幾張。
func (b *companion) scrollsShort(scrollID int32) int32 {
	return max(int32(b.temper(scrollID).left())-b.count(scrollID), 0)
}

// temperings 是向旅人諮詢員買哪幾張卷軸要按的按鈕：武器的都買齊了才買防具的，錢留夠買水的。
func (b *companion) temperings() (actions []string) {
	purse := b.savings() - temperKeep
	if purse < ivoryScrolls[ivoryArmorScrollID].price { // 最便宜的也買不起
		return nil
	}
	scrollID := int32(ivoryWeaponScrollID)
	n := b.scrollsShort(scrollID)
	if n == 0 {
		scrollID = ivoryArmorScrollID
		if n = b.scrollsShort(scrollID); n > 0 && b.waitsFor(b.temper(scrollID).each, ivoryScrolls[scrollID].price) {
			return nil
		}
	}
	s := ivoryScrolls[scrollID]
	for ; n > 0 && purse >= s.price && len(actions) < temperMost; n-- {
		actions = append(actions, s.action)
		purse -= s.price
	}
	return actions
}

// waitsFor 判斷正在存錢買的東西是不是比一張 price 元、強千分之 each 的卷軸更划算，錢要先留著。
func (b *companion) waitsFor(each int, price int64) bool {
	if b.desire.item == 0 || enchants(b.desire.item) {
		return false
	}
	merit := b.merit(b.crew.book.items.Get(b.desire.item))
	return int64(merit)*gearFirst*price > int64(each)*withTax(b.desire.price)
}

// tempering 判斷這一件是不是正打算用象牙塔卷軸強化，不能丟掉。
func (b *companion) tempering(it bagItem) bool {
	for scrollID := range ivoryScrolls {
		if it.info != nil && slices.Contains(tempers(scrollID), it.info.ItemID) && b.temper(scrollID).id == it.id {
			return true
		}
	}
	return false
}
