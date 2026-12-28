package persist

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 連線池關閉後，所有讀寫方法都要回錯誤，不可 panic 也不可吞掉錯誤。
func TestRepositoriesReportClosedPool(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	closed, err := NewDB(ctx, config.DatabaseConfig{DSN: db.Pool.Config().ConnString(), MaxOpenConns: 1}, zap.NewNop())
	if err != nil {
		t.Fatal("連線失敗")
	}
	closed.Close()

	snap := InventorySnapshot{CharID: 1, Inv: world.NewInventory(), Equip: &world.Equipment{}}
	chars, clans, wh := NewCharacterRepo(closed), NewClanRepo(closed), NewWarehouseRepo(closed)
	calls := map[string]func() error{
		"帳號讀取":     func() error { _, e := NewAccountRepo(closed).Load(ctx, "x"); return e },
		"帳號角色欄位":   func() error { _, e := NewAccountRepo(closed).AddCharacterSlot(ctx, "x", 1); return e },
		"拍賣讀取":     func() error { _, e := NewAuctionRepo(closed).LoadAll(ctx); return e },
		"好友讀取":     func() error { _, e := NewBuddyRepo(closed).LoadByCharID(ctx, 1); return e },
		"狀態讀取":     func() error { _, e := NewBuffRepo(closed).LoadByCharID(ctx, 1); return e },
		"狀態存檔":     func() error { return NewBuffRepo(closed).SaveBuffs(ctx, 1, []BuffRow{{}}) },
		"城堡讀取":     func() error { _, e := NewCastleRepo(closed).LoadAll(ctx); return e },
		"城堡稅率":     func() error { return NewCastleRepo(closed).UpdateTaxRate(ctx, 1, 1) },
		"城堡寶庫":     func() error { return NewCastleRepo(closed).UpdatePublicMoney(ctx, 1, 1) },
		"城堡戰時":     func() error { return NewCastleRepo(closed).UpdateWarTime(ctx, 1, time.Now()) },
		"角色列表":     func() error { _, e := chars.LoadByAccount(ctx, "x"); return e },
		"角色位置":     func() error { return chars.SavePosition(ctx, "x", 1, 1, 1, 1) },
		"書籤讀取":     func() error { _, e := chars.LoadBookmarks(ctx, "x"); return e },
		"書籤存檔":     func() error { return chars.SaveBookmarks(ctx, "x", []BookmarkRow{{}}) },
		"魔法讀取":     func() error { _, e := chars.LoadKnownSpells(ctx, "x"); return e },
		"魔法存檔":     func() error { return chars.SaveKnownSpells(ctx, "x", []int32{1}) },
		"設定讀取":     func() error { _, e := chars.LoadCharConfig(ctx, 1); return e },
		"設定存檔":     func() error { return chars.SaveCharConfig(ctx, 1, []byte{1}) },
		"地圖時間讀取":   func() error { _, e := chars.LoadMapTimes(ctx, "x"); return e },
		"地圖時間存檔":   func() error { return chars.SaveMapTimes(ctx, "x", map[int]int{1: 1}) },
		"依名稱讀取":    func() error { _, e := chars.LoadByName(ctx, "x"); return e },
		"解除婚姻":     func() error { return chars.ClearPartner(ctx, 1, 2) },
		"血盟讀取":     func() error { _, _, e := clans.LoadAll(ctx); return e },
		"血盟加入":     func() error { return clans.AddMember(ctx, 1, "x", 1, "x", 1) },
		"血盟公告":     func() error { return clans.UpdateAnnouncement(ctx, 1, nil) },
		"血盟備註":     func() error { return clans.UpdateMemberNotes(ctx, 1, 1, nil) },
		"血盟階級":     func() error { return clans.UpdateMemberRank(ctx, 1, 1, 1) },
		"離線角色血盟":   func() error { _, _, _, _, e := clans.LoadOfflineCharClan(ctx, "x"); return e },
		"盟徽":       func() error { return clans.UpdateEmblemID(ctx, 1, 1) },
		"盟徽顯示":     func() error { return clans.UpdateEmblemStatus(ctx, 1, 1) },
		"最大盟徽":     func() error { _, e := clans.MaxEmblemID(ctx); return e },
		"血盟城堡":     func() error { return clans.UpdateHasCastle(ctx, 1, 1) },
		"血盟小屋":     func() error { return clans.UpdateHasHouse(ctx, 1, 1) },
		"血盟合併":     func() error { return clans.MergeClans(ctx, 1, 2, "x", 1, 1, 1) },
		"黑名單讀取":    func() error { _, e := NewExcludeRepo(closed).LoadByCharID(ctx, 1); return e },
		"黑名單加入":    func() error { return NewExcludeRepo(closed).Add(ctx, 1, "x") },
		"小屋讀取":     func() error { _, e := NewHouseRepo(closed).LoadAll(ctx); return e },
		"小屋地下室":    func() error { return NewHouseRepo(closed).UpdateBasement(ctx, 1, true) },
		"小屋名稱":     func() error { return NewHouseRepo(closed).UpdateName(ctx, 1, "x") },
		"小屋欠稅":     func() error { _, e := NewHouseRepo(closed).LoadTaxDue(ctx, time.Now()); return e },
		"小屋收回":     func() error { return NewHouseRepo(closed).Foreclose(ctx, &AuctionEntry{}, time.Now()) },
		"血盟推薦":     func() error { _, _, e := NewClanMatchingRepo(closed).LoadAll(ctx); return e },
		"村莊讀取":     func() error { _, e := NewTownRepo(closed).LoadAll(ctx); return e },
		"村莊營業額":    func() error { return NewTownRepo(closed).AddSales(ctx, 1, 1, 1, 1) },
		"村莊換日":     func() error { return NewTownRepo(closed).StartDay(ctx) },
		"村莊結算":     func() error { _, e := NewTownRepo(closed).SettleMonth(ctx, nil); return e },
		"小屋稅期":     func() error { return NewHouseRepo(closed).UpdateTaxDeadline(ctx, 1, time.Now()) },
		"旅館讀取":     func() error { _, e := NewInnRepo(closed).LoadAll(ctx); return e },
		"道具讀取":     func() error { _, e := NewItemRepo(closed).LoadByCharID(ctx, 1); return e },
		"道具新增":     func() error { return NewItemRepo(closed).AddNewItems(ctx, 1, []NewItem{{}}) },
		"背包存檔":     func() error { return NewItemRepo(closed).SaveInventory(ctx, 1, snap.Inv, snap.Equip) },
		"多人背包存檔":   func() error { return NewItemRepo(closed).SaveInventories(ctx, snap) },
		"信件讀取":     func() error { _, e := NewMailRepo(closed).LoadByInbox(ctx, 1, 0); return e },
		"寵物讀取":     func() error { _, e := NewPetRepo(closed).LoadByItemObjID(ctx, 1); return e },
		"寵物存檔":     func() error { return NewPetRepo(closed).Save(ctx, &PetRow{}) },
		"寵物清單":     func() error { _, e := NewPetRepo(closed).LoadByItemObjIDs(ctx, []int32{1}); return e },
		"家具讀取":     func() error { _, e := NewFurnitureRepo(closed).LoadAll(ctx); return e },
		"任務讀取":     func() error { _, e := NewQuestRepo(closed).LoadAll(ctx, 1); return e },
		"賽跑讀取":     func() error { _, e := NewRaceRepo(closed).LoadAll(ctx); return e },
		"倉庫讀取":     func() error { _, e := wh.Load(ctx, "x", 3); return e },
		"倉庫堆疊":     func() error { return wh.AddToStack(ctx, 1, 1) },
		"倉庫存入":     func() error { _, e := wh.Deposit(ctx, WarehouseItem{}); return e },
		"倉庫存入並存背包": func() error { _, e := wh.DepositWithInventory(ctx, WarehouseItem{}, snap); return e },
		"倉庫堆疊並存背包": func() error { return wh.AddToStackWithInventory(ctx, 1, 1, snap) },
		"倉庫角色讀取":   func() error { _, e := wh.LoadByCharName(ctx, "x", 3); return e },
		"血盟倉庫紀錄":   func() error { _, e := wh.LoadClanWarehouseHistory(ctx, 1); return e },
	}
	for name, call := range calls {
		if err := call(); err == nil {
			t.Errorf("%s：連線池關閉時要回錯誤", name)
		}
	}
}
