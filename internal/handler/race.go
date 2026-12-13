package handler

import (
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// RaceManager 食人妖精賽跑（Java: L1BugBearRace）。賽跑管理員（賽西、波金、波麗）透過它
// 顯示賽況、販售本場彩券、收購已開獎的彩券。
type RaceManager interface {
	// IsManager 是否為賽跑管理員 NPC。
	IsManager(npcID int32) bool
	// TalkHTML 依目前賽況回傳對話頁（Java: maeno1 / maeno3 / maeno5）。
	TalkHTML() string
	// StatusPage 回傳選手狀態頁（maeno4）的資料；沒有選手時回傳 nil。
	StatusPage() []string
	// Shop 回傳加上本場彩券的商店。base 是管理員在 shop_list 的設定，可能為 nil。
	Shop(base *data.Shop) *data.Shop
	// RecordBet 記錄玩家買下的彩券。不是本場彩券時忽略。
	RecordBet(itemID, count int32)
	// TicketPrice 彩券收購價；尚未開獎的彩券 ok 為 false。
	TicketPrice(itemID int32) (price int32, ok bool)
}

// shopFor 取得 NPC 的商店；賽跑管理員會帶上本場彩券。
func shopFor(npcID int32, deps *Deps) *data.Shop {
	shop := deps.Shops.Get(npcID)
	if deps.Race != nil && deps.Race.IsManager(npcID) {
		return deps.Race.Shop(shop)
	}
	return shop
}

// PurchasePrice 商店收購 itemID 的單價；不收購時 ok 為 false。
// 彩券依開獎結果計價（Java: L1AssessedItem），商店須有收購 40309 的設定。
func PurchasePrice(shop *data.Shop, itemID int32, deps *Deps) (int32, bool) {
	if shop == nil {
		return 0, false
	}
	if _, _, ticket := data.RaceTicketOf(itemID); ticket {
		if deps.Race == nil {
			return 0, false
		}
		if _, ok := PurchasePrice(shop, data.RaceTicketItemID, deps); !ok {
			return 0, false
		}
		return deps.Race.TicketPrice(itemID)
	}
	for _, pi := range shop.PurchasingItems {
		if pi.ItemID == itemID {
			return pi.PurchasingPrice, true
		}
	}
	return 0, false
}

// handleRaceTalk 賽跑管理員的對話。回傳 false 表示不是賽跑管理員。
func handleRaceTalk(sess *net.Session, npc *world.NpcInfo, objID int32, deps *Deps) bool {
	if deps.Race == nil || !deps.Race.IsManager(npc.NpcID) {
		return false
	}
	sendHypertext(sess, objID, deps.Race.TalkHTML())
	return true
}

// handleRaceStatus 賽跑管理員的「選手狀態」（Java: C_NPCAction "status" → maeno4）。
func handleRaceStatus(sess *net.Session, npc *world.NpcInfo, objID int32, action string, deps *Deps) bool {
	if action != "status" || deps.Race == nil || !deps.Race.IsManager(npc.NpcID) {
		return false
	}
	if page := deps.Race.StatusPage(); page != nil {
		sendHypertextWithData(sess, objID, "maeno4", page)
	}
	return true
}
