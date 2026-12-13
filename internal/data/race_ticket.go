package data

import "fmt"

// 食人妖精賽跑彩券（Java: item 40309 + race_ticket 表）。
// Java 以道具名稱「票名 場次-選手」區分不同彩券；這裡把場次與選手編進道具 ID，
// 每一種彩券就是一個獨立的道具樣板，堆疊、倉庫、交易、存檔都不必特別處理。
const (
	RaceTicketItemID   int32 = 40309
	raceTicketBase     int32 = 1_000_000_000
	raceTicketRunners  int32 = 32 // 每場預留的選手編號空間（實際 1–20）
	raceTicketMaxRound int32 = (1<<31 - 1 - raceTicketBase) / raceTicketRunners
)

// RaceTicketID 回傳第 round 場、選手編號 runner（1–20）的彩券道具 ID。
func RaceTicketID(round, runner int32) int32 {
	return raceTicketBase + round*raceTicketRunners + runner
}

// RaceTicketOf 從道具 ID 解出場次與選手編號；不是彩券時 ok 為 false。
func RaceTicketOf(itemID int32) (round, runner int32, ok bool) {
	if itemID <= raceTicketBase {
		return 0, 0, false
	}
	n := itemID - raceTicketBase
	round, runner = n/raceTicketRunners, n%raceTicketRunners
	if round <= 0 || round > raceTicketMaxRound || runner < 1 || runner > 20 {
		return 0, 0, false
	}
	return round, runner, true
}

// raceTicketInfo 以 40309 為底產生彩券樣板，名稱加上「場次-選手」（Java: L1ShopItem.setName）。
// 每次呼叫都回傳新的物件，不寫入表內，可從多個 goroutine 同時讀取。
func (t *ItemTable) raceTicketInfo(itemID int32) *ItemInfo {
	round, runner, ok := RaceTicketOf(itemID)
	if !ok {
		return nil
	}
	base := t.items[RaceTicketItemID]
	if base == nil {
		return nil
	}
	info := *base
	info.ItemID = itemID
	info.Name = fmt.Sprintf("%s %d-%d", base.Name, round, runner)
	return &info
}
