package world

// MaxStackCount 是單一疊道具（含金幣）的數量上限（Java: L1Inventory.MAX_AMOUNT）。
const MaxStackCount int32 = 2_000_000_000

// AddCount 回傳 a+b，超過上限時停在上限，避免 int32 溢位成負數。
// 用於不能拒收的入帳（退款、退還道具）；可以拒絕的操作應先以 StackFits 檢查。
func AddCount(a, b int32) int32 {
	return int32(min(int64(a)+int64(b), int64(MaxStackCount)))
}

// StackFits 回報再收下 add 個 itemID 之後，該疊是否仍在上限內。
func (inv *Inventory) StackFits(itemID int32, add int64) bool {
	var have int64
	if it := inv.FindByItemID(itemID); it != nil {
		have = int64(it.Count)
	}
	return have+add <= int64(MaxStackCount)
}
