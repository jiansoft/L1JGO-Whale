package persist

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"

	"github.com/l1jgo/server/internal/config"
)

// nobody 是沒有主人的空背包，只看倉庫時用。
var nobody = InventorySnapshot{Inv: world.NewInventory()}

// store 放一樣道具進倉庫，回傳那一列的編號。
func store(t *testing.T, wh *WarehouseRepo, item WarehouseItem) int32 {
	t.Helper()
	v := &WarehouseVisit{Moves: []WarehouseMove{{Item: item}}, Snap: nobody}
	ok(t, wh.Move(t.Context(), v))
	return v.Moves[0].RowID
}

// 倉庫與城堡寶庫異動和整份背包同一個交易提交；任一步失敗全部回滾。
func TestTransfersWithInventory(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	must[*AccountRow](t)(NewAccountRepo(db).Create(ctx, "wh", "pw", "", ""))
	hero := &CharacterRow{AccountName: "wh", Name: "倉管"}
	ok(t, NewCharacterRepo(db).Create(ctx, hero))
	items := NewItemRepo(db)
	wh := NewWarehouseRepo(db)

	inv := world.NewInventory()
	inv.AddItem(40010, 7, "藥水", 0, 0, true, 1)
	snap := InventorySnapshot{CharID: hero.ID, Inv: inv, Equip: &world.Equipment{}}
	saved := func() int32 {
		t.Helper()
		var n int32
		for _, r := range must[[]ItemRow](t)(items.LoadByCharID(ctx, hero.ID)) {
			n += r.Count
		}
		return n
	}

	const clan = 77
	potion, gem := WarehouseItem{AccountName: "wh", WhType: 5, ItemID: 40010, Count: 3}, WarehouseItem{AccountName: "wh", WhType: 5, ItemID: 40044, Count: 8}
	// move 走一趟血盟倉庫，每一項都記進歷史
	move := func(snap InventorySnapshot, histType int, moves ...WarehouseMove) error {
		v := &WarehouseVisit{Moves: moves, Snap: snap, ClanID: clan, CharName: "倉管", Type: histType}
		for _, m := range moves {
			v.Notes = append(v.Notes, WarehouseNote{ItemName: fmt.Sprint("第", m.RowID, "列"), Count: max(m.Delta, -m.Delta, m.Item.Count)})
		}
		return wh.Move(ctx, v)
	}
	shelf := func() string { // 倉庫裡每一列的「道具×數量」
		t.Helper()
		var out []string
		for _, it := range must[[]WarehouseItem](t)(wh.Load(ctx, "wh", 5)) {
			out = append(out, fmt.Sprint(it.ItemID, "×", it.Count))
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	history := func() string { // 由新到舊
		t.Helper()
		var out []string
		for _, e := range must[[]ClanWarehouseHistoryEntry](t)(wh.LoadClanWarehouseHistory(ctx, clan)) {
			out = append(out, fmt.Sprint(e.CharName, e.Type, e.ItemName, e.ItemCount))
		}
		return strings.Join(out, " ")
	}

	// 一次放兩種：各自成為一列，編號寫回來
	put := []WarehouseMove{{Item: potion}, {Item: gem}}
	ok(t, move(snap, 0, put...))
	if put[0].RowID == 0 || put[1].RowID <= put[0].RowID || shelf() != "40010×3 40044×8" || saved() != 7 {
		t.Fatalf("放兩種：%+v 倉庫 %s 背包 %d", put, shelf(), saved())
	}
	id, gems := put[0].RowID, put[1].RowID
	if got := history(); got != "倉管0第0列8 倉管0第0列3" {
		t.Fatalf("歷史要照放的順序：%s", got)
	}

	// 一次裡同時有疊上去的、領一部分的、同一列領兩次的
	inv.Items[0].Count = 5
	ok(t, move(snap, 1, WarehouseMove{RowID: id, Delta: 2}, WarehouseMove{RowID: gems, Delta: -1}, WarehouseMove{RowID: gems, Delta: -4}))
	if shelf() != "40010×5 40044×3" || saved() != 5 {
		t.Fatalf("疊上去並領一部分：倉庫 %s 背包 %d", shelf(), saved())
	}
	if got := history(); !strings.HasPrefix(got, fmt.Sprintf("倉管1第%d列4 倉管1第%d列1 倉管1第%d列2 ", gems, gems, id)) {
		t.Fatalf("歷史：%s", got)
	}

	// 有一項不行就全部不算：倉庫、歷史和背包都不變
	bad := InventorySnapshot{CharID: hero.ID + 999, Inv: inv, Equip: &world.Equipment{}} // 角色不存在，背包寫不進去
	before := history()
	inv.Items[0].Count = 6
	for name, try := range map[string]func() error{
		"疊到不存在的一列": func() error {
			return move(snap, 0, WarehouseMove{Item: gem}, WarehouseMove{RowID: gems + 999, Delta: 1})
		},
		"領的比有的多": func() error {
			return move(snap, 1, WarehouseMove{RowID: id, Delta: -1}, WarehouseMove{RowID: gems, Delta: -4})
		},
		"背包寫不進去": func() error {
			return move(bad, 0, WarehouseMove{Item: gem}, WarehouseMove{RowID: id, Delta: 1}, WarehouseMove{RowID: gems, Delta: -3})
		},
	} {
		if err := try(); err == nil {
			t.Errorf("%s：要回錯誤", name)
		}
		if shelf() != "40010×5 40044×3" || saved() != 5 || history() != before {
			t.Errorf("%s：全部都不能變，倉庫 %s 背包 %d 歷史 %s", name, shelf(), saved(), history())
		}
	}

	// 領完就刪掉那一列；個人倉庫（沒有血盟編號）不記歷史
	ok(t, wh.Move(ctx, &WarehouseVisit{Moves: []WarehouseMove{{RowID: gems, Delta: -3}}, Snap: snap, CharName: "倉管", Type: 1, Notes: []WarehouseNote{{ItemName: "寶石", Count: 3}}}))
	if shelf() != "40010×5" || saved() != 6 || history() != before || count(t, db, `SELECT COUNT(*) FROM clan_warehouse_history`) != 5 {
		t.Fatalf("領完：倉庫 %s 背包 %d 歷史 %s", shelf(), saved(), history())
	}

	castles := NewCastleRepo(db)
	ok(t, castles.UpdatePublicMoneyWithInventory(ctx, 1, 1234, snap))
	states := must[[]CastleState](t)(castles.LoadAll(ctx))
	if states[0].PublicMoney != 1234 && states[0].CastleID == 1 {
		t.Fatalf("寶庫=%d", states[0].PublicMoney)
	}
	if err := castles.UpdatePublicMoneyWithInventory(ctx, 999, 1, snap); err == nil {
		t.Fatal("不存在的城堡要失敗")
	}
	if err := castles.UpdatePublicMoneyWithInventory(ctx, 1, 1, bad); err == nil {
		t.Fatal("背包寫入失敗要回錯誤")
	}

	// 連線已關閉：開交易就失敗。
	closed, err := NewDB(ctx, config.DatabaseConfig{DSN: db.Pool.Config().ConnString(), MaxOpenConns: 1}, zap.NewNop())
	if err != nil {
		t.Fatal("連線失敗")
	}
	closed.Close()
	if err := NewWarehouseRepo(closed).Move(ctx, &WarehouseVisit{Snap: snap}); err == nil {
		t.Fatal("關閉的連線要回錯誤")
	}
	if err := NewCastleRepo(closed).UpdatePublicMoneyWithInventory(ctx, 1, 1, snap); err == nil {
		t.Fatal("關閉的連線要回錯誤")
	}
}
