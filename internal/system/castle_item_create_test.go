package system

import (
	stdnet "net"
	"os"
	"path/filepath"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func TestCastleWarGiftUsesItemCreate(t *testing.T) {
	client, server := stdnet.Pipe()
	defer client.Close()
	defer server.Close()

	warGifts := testWarGiftTable(t)
	ws := world.NewState()
	sess := l1net.NewSession(server, 1, 4, 16, 0, zap.NewNop())
	player := &world.PlayerInfo{
		SessionID: 1,
		CharID:    1,
		Name:      "castle-test",
		ClanID:    7,
		Session:   sess,
		Inv:       world.NewInventory(),
	}
	ws.AddPlayer(player)

	itemCreate := &shopItemCreateStub{}
	sys := &CastleSystem{
		deps: &handler.Deps{
			World:      ws,
			WarGifts:   warGifts,
			Items:      testItemTable(t),
			ItemCreate: itemCreate,
			Log:        zap.NewNop(),
		},
	}

	sys.distributeWarGifts(1, &handler.CastleInfo{OwnerClanID: 7})

	if itemCreate.calls != 1 {
		t.Fatalf("ItemCreate 呼叫次數錯誤：got %d want 1", itemCreate.calls)
	}
	if itemCreate.itemID != 1001 || itemCreate.count != 2 {
		t.Fatalf("ItemCreate 參數錯誤：got item=%d count=%d want item=1001 count=2", itemCreate.itemID, itemCreate.count)
	}
}

// 沒有資料庫時提款直接放進背包（併入既有金幣），不經 ItemCreate；背包滿且沒有金幣時回 263。
func TestCastleWithdrawAddsAdenaToInventory(t *testing.T) {
	client, server := stdnet.Pipe()
	defer client.Close()
	defer server.Close()

	sess := l1net.NewSession(server, 1, 4, 16, 0, zap.NewNop())
	player := &world.PlayerInfo{
		SessionID: 1,
		CharID:    1,
		Name:      "castle-test",
		ClanID:    7,
		ClanRank:  world.ClanRankPrince,
		Session:   sess,
		Inv:       world.NewInventory(),
	}
	itemCreate := &shopItemCreateStub{}
	sys := &CastleSystem{
		deps: &handler.Deps{
			Items:      testItemTable(t),
			ItemCreate: itemCreate,
			Log:        zap.NewNop(),
		},
		castles: map[int32]*handler.CastleInfo{
			1: {CastleID: 1, OwnerClanID: 7, PublicMoney: 500},
		},
	}

	sys.Withdraw(sess, player, 1, 120)

	if itemCreate.calls != 0 {
		t.Fatalf("提款不應經 ItemCreate：got %d", itemCreate.calls)
	}
	if a := player.Inv.FindByItemID(world.AdenaItemID); a == nil || a.Count != 120 || a.Bless != 1 {
		t.Fatalf("背包金幣錯誤：%+v", a)
	}
	if sys.castles[1].PublicMoney != 380 {
		t.Fatalf("城堡資金扣除錯誤：got %d want 380", sys.castles[1].PublicMoney)
	}
	if !player.Dirty {
		t.Fatal("領出金幣成功後應標記玩家 Dirty")
	}

	sys.Withdraw(sess, player, 1, 80)
	if a := player.Inv.FindByItemID(world.AdenaItemID); a.Count != 200 || sys.castles[1].PublicMoney != 300 {
		t.Fatalf("第二次提款要併入既有金幣：%d 公庫=%d", a.Count, sys.castles[1].PublicMoney)
	}

	full := &world.PlayerInfo{SessionID: 1, CharID: 2, ClanID: 7, ClanRank: world.ClanRankPrince, Session: sess, Inv: world.NewInventory()}
	for range world.MaxInventorySize {
		full.Inv.AddItem(1, 1, "劍", 0, 0, false, 1)
	}
	sys.Withdraw(sess, full, 1, 50)
	if full.Inv.FindByItemID(world.AdenaItemID) != nil || sys.castles[1].PublicMoney != 300 {
		t.Fatal("背包滿時不可提款")
	}
}

func testWarGiftTable(t *testing.T) *data.WarGiftTable {
	t.Helper()
	path := filepath.Join(t.TempDir(), "war_gift.yaml")
	raw := []byte("gifts:\n  - castle_id: 1\n    items:\n      - item_id: 1001\n        count: 2\n")
	if err := os.WriteFile(path, raw, 0644); err != nil {
		t.Fatalf("寫入攻城禮物測試資料失敗：%v", err)
	}
	table, err := data.LoadWarGiftTable(path)
	if err != nil {
		t.Fatalf("載入攻城禮物測試資料失敗：%v", err)
	}
	return table
}
