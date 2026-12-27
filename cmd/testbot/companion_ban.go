package main

import (
	"fmt"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// ============================================================
// 不准拿的武器：伺服器主人規定機器人都不能用末日刀。身上有的先換成別把，再丟進垃圾桶；
// 之後打到、撿到的也一樣。沒有別把可換的空手去買，見 aspire。
// ============================================================

const (
	doomBladeID  = 60
	renounceNext = 3 * time.Second // 換武器或丟掉之後，隔多久再看有沒有成功
	shopGrade    = 7               // 高手的武器強化不到這麼多，就是自己買或打來的，還要再找更好的
)

// forbidden 判斷是不是不准拿的武器。
func forbidden(info *data.ItemInfo) bool { return info != nil && info.ItemID == doomBladeID }

// renounce 丟掉不准拿的武器：拿在手上時先換成最好的另一把；沒有要丟的時候是 nil。
func (b *companion) renounce(now time.Time) *packet.Writer {
	if now.Before(b.nextRenounce) {
		return nil
	}
	banned, best, most := -1, -1, 0.0
	for i, it := range b.bag {
		switch {
		case forbidden(it.info):
			banned = i
		case it.info != nil && it.info.Category == data.CategoryWeapon && usable(it.info, b.class, b.level):
			if f := b.force(it.info, it.enchant); f > most {
				best, most = i, f
			}
		}
	}
	if banned < 0 {
		return nil
	}
	b.nextRenounce = now.Add(renounceNext)
	it := b.bag[banned]
	if it.equipped {
		if best >= 0 {
			return useItem(b.bag[best].id)
		}
		return useItem(it.id) // 沒有別把，先放下來
	}
	fmt.Printf("🗑 %s「%s」丟掉%s\n", now.Format(time.TimeOnly), b.charName, it.info.Name)
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_DESTROY_ITEM)
	w.WriteD(it.id)
	w.WriteD(max(it.count, 1))
	return w
}

// rearming 判斷高手是不是還要自己找更好的武器；其他裝備都已經是最好的，不用買。
func (b *companion) rearming() bool {
	i := b.wearing(world.SlotWeapon)
	return b.mentor && (i < 0 || !forbidden(b.bag[i].info) && b.bag[i].enchant < shopGrade)
}
