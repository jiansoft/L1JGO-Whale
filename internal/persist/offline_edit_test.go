package persist

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 直接改資料庫裡角色資料的，都要讓正在登入的人知道讀到的可能是舊的；只存自己的資料不算。
func TestOfflineEditsAreCounted(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	chars, clans, bids := NewCharacterRepo(db), NewClanRepo(db), NewAuctionRepo(db)
	snap := InventorySnapshot{CharID: 1, Inv: world.NewInventory(), Equip: &world.Equipment{}}
	for name, tt := range map[string]struct {
		edit func()
		want uint64
	}{
		"加入血盟":   {func() { _ = clans.AddMember(ctx, 1, "x", 1, "x", 1) }, 1},
		"離開血盟":   {func() { _ = clans.RemoveMember(ctx, 1, 1) }, 1},
		"解散血盟":   {func() { _ = clans.DissolveClan(ctx, 1) }, 1},
		"血盟階級":   {func() { _ = clans.UpdateMemberRank(ctx, 1, 1, 1) }, 1},
		"血盟合併":   {func() { _ = clans.MergeClans(ctx, 1, 2, "x", 1, 1, 1) }, 1},
		"解除婚姻":   {func() { _ = chars.ClearPartner(ctx, 1, 2) }, 1},
		"重置地圖時間": {func() { _ = chars.ResetAllMapTimes(ctx) }, 1},
		"退回拍賣金幣": {func() { _ = bids.RefundOfflineGold(ctx, 1, 1) }, 1},
		"出價":     {func() { _ = bids.PlaceBidWithInventory(ctx, 1, 1, "x", 1, 0, snap, nil) }, 1},
		"村莊結算":   {func() { _, _ = NewTownRepo(db).SettleMonth(ctx, nil) }, 1},
		"記錄上線":   {func() { _ = chars.SetOnline(ctx, 1, true) }, 0},
	} {
		before := chars.OfflineEdits()
		tt.edit()
		if got := chars.OfflineEdits() - before; got != tt.want {
			t.Errorf("%s 記了 %d 次", name, got)
		}
	}
}
