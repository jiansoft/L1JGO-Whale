package main

import (
	"strings"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

const (
	silverArrowID = 40744
	silverLow     = 100 // 少於幾支就去買
	silverMost    = 500 // 一次買幾支；五支一到五元，只用來打怕銀的怪物
	silverBonus   = 10  // 銀製的武器打不死系多 1～20 點傷害，取平均
)

// fearsSilver 判斷這種怪物怕不怕銀製的武器。
func fearsSilver(t *data.NpcTemplate) bool {
	return t != nil && (t.UndeadType == data.UndeadNormal || t.UndeadType == data.UndeadBoss || t.UndeadType == data.UndeadSilverOnly)
}

// silvery 判斷是不是銀、米索莉或奧里哈魯根做的，伺服器對這三種一視同仁。
func silvery(info *data.ItemInfo) bool {
	return info.Material == "silver" || info.Material == "mithril" || info.Material == "oriharukon"
}

// arrowDice 是這種箭打這種怪物的傷害骰。
func arrowDice(info *data.ItemInfo, t *data.NpcTemplate) int {
	if t != nil && strings.EqualFold(t.Size, "large") {
		return info.DmgLarge
	}
	return info.DmgSmall
}

// quiver 挑打這種怪物要射的箭，choice 是身上不只一種。怕銀的用銀箭，其他的射普通的，銀箭留著。
func (b *companion) quiver(t *data.NpcTemplate) (arrow bagItem, choice bool) {
	most := 0
	for _, it := range b.bag {
		if it.info == nil || it.info.ItemType != "arrow" || it.count <= 0 {
			continue
		}
		choice = choice || arrow.info != nil && arrow.info != it.info
		worth := arrowDice(it.info, t)
		switch {
		case silvery(it.info) && fearsSilver(t):
			worth += silverBonus
		case it.info.ItemID == silverArrowID:
			worth -= 2
		}
		if arrow.info == nil || worth > most {
			arrow, most = it, worth
		}
	}
	return arrow, choice
}

// nock 換成適合這隻怪物的箭；身上只有一種，或已經選好了，就不用換。伺服器沒選過時用背包裡的第一種。
func (b *companion) nock(t *data.NpcTemplate) *packet.Writer {
	arrow, choice := b.quiver(t)
	if !choice || arrow.info.ItemID == b.nocked {
		return nil
	}
	b.nocked = arrow.info.ItemID
	return useItem(arrow.id)
}
