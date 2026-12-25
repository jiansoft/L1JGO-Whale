package system

import (
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// deadlyBoxes 打開後會死亡的寶箱：靈魂水晶、黑暗安特的水果、魔族的卷軸。
var deadlyBoxes = map[int32]bool{40576: true, 40577: true, 40578: true, 40411: true, 49013: true}

// boxClass 限定職業才能打開的寶箱（職業代號同 PlayerInfo.ClassType）。
var boxClass = map[int32]int16{40576: 2, 40577: 3, 40578: 1}

// chargedBox 是有使用次數的寶箱（多魯嘉之袋）。
const chargedBox int32 = 46000

// OpenTreasureBox 打開寶箱（Java: C_ItemUSe type 16 → L1TreasureBox.open）。
// 有 DelayEffect 的單件寶箱不消耗，隔一段時間可以再開。
func (s *ItemUseSystem) OpenTreasureBox(sess *net.Session, player *world.PlayerInfo, item *world.InvItem, info *data.ItemInfo, box *data.TreasureBox) {
	if class, limited := boxClass[box.BoxID]; limited && player.ClassType != class {
		handler.SendServerMessage(sess, 264) // 你的職業無法使用此道具
		return
	}
	now := time.Now().Unix()
	if wait := item.LastUsedAt + int64(info.DelayEffect) - now; info.DelayEffect > 0 && item.LastUsedAt > 0 && wait > 0 {
		sendItemDelayEffectMessage(sess, item.Name, wait)
		return
	}
	if !s.roomForBox(sess, player, box) {
		return
	}

	switch {
	case info.DelayEffect == 0 || info.Stackable:
		s.ConsumeBoxItem(sess, player, item)
	case box.BoxID == chargedBox:
		item.ChargeCount--
		if item.ChargeCount < 1 {
			s.ConsumeBoxItem(sess, player, item)
			break
		}
		handler.SendItemCountUpdate(sess, item)
	}
	if info.DelayEffect > 0 {
		item.LastUsedAt = now
	}
	player.Dirty = true

	for _, reward := range box.Open() {
		if _, ok := s.deps.ItemCreate.GiveItem(sess, player, reward.ItemID, reward.Count); ok {
			handler.SendServerMessageArgs(sess, 403, countedName(itemName(s.deps, reward.ItemID), reward.Count))
		}
	}
	if deadlyBoxes[box.BoxID] && s.deps.Death != nil {
		s.deps.Death.KillPlayer(player, "寶箱")
	}
}

// roomForBox 開箱前確認放得下。隨機寶箱要每一項都放得下才開，
// 否則玩家可以用塞滿的背包一直重試到開出想要的道具。
func (s *ItemUseSystem) roomForBox(sess *net.Session, player *world.PlayerInfo, box *data.TreasureBox) bool {
	items := make([]data.NpcScriptItem, len(box.Items))
	for i, it := range box.Items {
		items[i] = data.NpcScriptItem{ItemID: it.ItemID, Amount: it.Count}
	}
	if !box.Random {
		return hasRoomFor(s.deps, sess, player, items, 1)
	}
	for i := range items {
		if !hasRoomFor(s.deps, sess, player, items[i:i+1], 1) {
			return false
		}
	}
	return true
}
