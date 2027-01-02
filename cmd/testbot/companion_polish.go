package main

import (
	"slices"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// ============================================================
// 強化裝備：卷軸比大部分的裝備還貴，普通的裝備很快就會換掉，強化了也是白花錢。
// 所以只強化值得一直穿下去的；要不要存錢買卷軸，和其他想買的東西一起比哪個划算。
// 超過安定值失敗會整件消失，背包裡有差不多好的備品才衝。
// ============================================================

const (
	polishFrom  = 20   // 幾級以後才強化：之前裝備換得太快
	polishAhead = 5    // 再幾級就能穿的好裝備也算進去
	polishPrice = 4    // 比卷軸貴這麼多倍的裝備一時買不起，不用等它
	worthPolish = 5    // 強千分之幾才值得強化
	outclass    = 1.05 // 還不能拿的武器要強這麼多倍才等
	gambleSteps = 3    // 超過安定值最多再衝幾級
	gambleCeil  = 9    // 最高衝到 +9：+10 的裝備是要丟掉的
	gambleOdds  = 3    // 超過安定值大約三次成功一次，划不划算要打折
	spareWorth  = 0.95 // 換上備品還有現在的幾成本事，才算差不多好
)

// enchants 判斷是不是強化武器或盔甲的卷軸。
func enchants(itemID int32) bool { return itemID == weaponScrollID || itemID == armorScrollID }

// ivory 判斷這件是不是只能用象牙塔卷軸強化。
func ivory(itemID int32) bool {
	return slices.Contains(ivoryWeapons, itemID) || slices.Contains(ivoryArmors, itemID)
}

// enchantTarget 是這種卷軸最值得強化的一件裝備，最高到 ceiling；沒有時 ok 是 false。
// 自己練功的人只強化值得留著的；跟著主人的，主人給卷軸就用。
func (b *companion) enchantTarget(scrollID int32) (best bagItem, ok bool) {
	most := 0
	for _, it := range b.bag {
		// 象牙塔系的裝備（含修練者系列）要用專用的卷軸，一般卷軸用了沒有任何事情發生
		if !it.equipped || it.info == nil || it.enchant >= b.ceiling(it) || ivory(it.info.ItemID) {
			continue
		}
		if (it.info.Category == data.CategoryWeapon) != (scrollID == weaponScrollID) || b.provident() && !b.keeps(it, scrollID) {
			continue
		}
		if g := b.prospect(it); !ok || g > most || g == most && b.crew.book.price[it.info.ItemID] > b.crew.book.price[best.info.ItemID] {
			best, most, ok = it, g, true
		}
	}
	return best, ok
}

// polish 是用掉一張這種卷軸比現在強千分之幾；沒有值得強化的裝備時是 0。
func (b *companion) polish(scrollID int32) int {
	it, ok := b.enchantTarget(scrollID)
	if !ok {
		return 0
	}
	return b.prospect(it)
}

// prospect 是再強化一次平均強千分之幾；超過安定值的要算上失敗。
func (b *companion) prospect(it bagItem) int {
	g := b.gain(it.info, it.enchant+1)
	if it.enchant >= it.info.SafeEnchant {
		g /= gambleOdds
	}
	return g
}

// ceiling 是這件裝備最高衝到幾。超過安定值要有備品。
// 跟著主人的人，和主人親手給的裝備，只衝到安定值。
func (b *companion) ceiling(it bagItem) int {
	safe := it.info.SafeEnchant
	if safe < 0 || !b.provident() || it.gift || it.enchant >= safe && !b.backed(it) {
		return safe
	}
	return max(safe, min(safe+gambleSteps, gambleCeil))
}

// backed 判斷穿著的這件爆掉了還有沒有得用。錢夠再買一件不算：買回來的沒有強化過，以前有人因此把 +6 的弓換成 +0 的。
func (b *companion) backed(it bagItem) bool {
	return slices.ContainsFunc(b.bag, func(o bagItem) bool { return b.standsIn(o, it) })
}

// standsIn 判斷背包裡的 o 能不能代替穿著的 it：換上去的本事差不多。
func (b *companion) standsIn(o, it bagItem) bool {
	if o.id == it.id || o.equipped || !it.equipped || o.info == nil || it.info == nil || o.info.Category == data.CategoryEtcItem ||
		slotOf(o.info) != slotOf(it.info) || !usable(o.info, b.class, b.level) || b.banned(o) {
		return false
	}
	least := b.prowess(b.worn(), nil) * spareWorth
	return slices.ContainsFunc(b.refits(o.info, o.enchant), func(set []bagItem) bool {
		return !slices.ContainsFunc(set, func(w bagItem) bool { return w.id == it.id }) && b.prowess(set, nil) >= least
	})
}

// staked 判斷 o 是不是要留著的備品：穿著的那件到了安定值、還能再衝，有它在才敢衝。不留的話一撿到就送給盟友，永遠沒有備品。
func (b *companion) staked(o bagItem) bool {
	if o.equipped || b.load >= loadComfort || b.level < polishFrom || !b.provident() {
		return false
	}
	return slices.ContainsFunc(b.bag, func(it bagItem) bool {
		return it.equipped && it.info != nil && !it.gift && it.info.SafeEnchant >= 0 && it.enchant >= it.info.SafeEnchant &&
			it.enchant < min(it.info.SafeEnchant+gambleSteps, gambleCeil) && !ivory(it.info.ItemID) && b.standsIn(o, it)
	})
}

// makeshift 判斷是不是沒有箭才暫時拿的武器，買到箭就會換回弓。
func (b *companion) makeshift(it bagItem) bool {
	return it.info.Category == data.CategoryWeapon && it.info.Type != "bow" && b.arrows() == 0 && b.ownsBow()
}

// keeps 判斷身上的這件裝備是不是好到會一直穿下去：買得起的東西裡，現在和再升幾級之後都沒有更好的。
func (b *companion) keeps(it bagItem, scrollID int32) bool {
	if b.level < polishFrom || b.makeshift(it) {
		return false
	}
	h, soon := b.crew.book, b.level+polishAhead
	most := int32(0) // 貴到這個價錢以上的先不考慮
	for _, w := range h.wares {
		if w.info.ItemID == scrollID {
			most = w.price * polishPrice
		}
	}
	wares := h.wares
	if len(b.offered) > 0 { // 只和去得了的店比：在等一把永遠買不到的武器時，手上的會一直不強化
		wares = b.offered
	}
	slot := slotOf(it.info)
	for _, w := range wares {
		if time.Now().Before(b.shunned[w.info.ItemID]) { // 剛剛去買不到
			continue
		}
		if w.info.Category == data.CategoryEtcItem || w.info == it.info || w.price > most || slotOf(w.info) != slot || !usable(w.info, b.class, soon) {
			continue
		}
		better := score(w.info, 0) > score(it.info, 0)
		switch {
		case usable(w.info, b.class, b.level):
			better = b.gain(w.info, 0) >= worthTravel
		case slot == world.SlotWeapon:
			better = b.taste(w.info)*b.force(w.info, 0) > b.taste(it.info)*b.force(it.info, 0)*outclass
		}
		if better {
			return false
		}
	}
	return true
}
