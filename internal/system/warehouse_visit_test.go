package system

import (
	"encoding/binary"
	"fmt"
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

const itemStrongPotion int32 = 40011 // 可堆疊

// newWarehouseDB 和 newWarehouseFlow 一樣，另外回傳資料庫，讓測試可以弄壞它。
func newWarehouseDB(t *testing.T) (*WarehouseSystem, *handler.Deps, *persist.DB) {
	t.Helper()
	db := newFlowDB(t)
	seedFlowChars(t, db, 1)
	deps := newFlowDeps(t)
	deps.WarehouseRepo = persist.NewWarehouseRepo(db)
	deps.Config.Gameplay.WarehousePersonalFee = 30
	return NewWarehouseSystem(deps), deps, db
}

// holdings 是背包與倉庫清單現在的樣子：每一格的物件編號與數量，順序也要一樣。
func holdings(p *world.PlayerInfo) string {
	var sb strings.Builder
	for _, it := range p.Inv.Items {
		fmt.Fprintf(&sb, "%d×%d ", it.ObjectID, it.Count)
	}
	sb.WriteString("倉庫 ")
	for _, wc := range p.WarehouseItems {
		fmt.Fprintf(&sb, "%d×%d ", wc.TempObjID, wc.Count)
	}
	return sb.String()
}

// bagNews 是客戶端收到的背包變動：+ 是多一樣、= 是數量改變、- 是不見了，後面是物件編號。
func bagNews(packets [][]byte) string {
	var news []string
	for _, pkt := range packets {
		if mark, ok := map[byte]string{packet.S_OPCODE_ADD_ITEM: "+", packet.S_OPCODE_CHANGE_ITEM_USE: "=", packet.S_OPCODE_REMOVE_INVENTORY: "-"}[pkt[0]]; ok {
			news = append(news, fmt.Sprint(mark, binary.LittleEndian.Uint32(pkt[1:5])))
		}
	}
	return strings.Join(news, " ")
}

// 一次放或領好幾種也只算一件事：寫不進資料庫時背包、倉庫、歷史全部維持原狀，客戶端也不會看到變動。
func TestWarehouseVisitIsAllOrNothing(t *testing.T) {
	s, deps, db := newWarehouseDB(t)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	clan := newFlowClan(t, deps, p)
	potion, dagger := give(t, deps, p, itemPotion, 50), give(t, deps, p, itemDagger, 1)
	strong, adena := give(t, deps, p, itemStrongPotion, 8), give(t, deps, p, world.AdenaItemID, 100)
	s.HandleWarehouseOp(sess, dwords(potion.ObjectID, 20), opClanDeposit, 1, p)

	history := func() string { // 由新到舊
		t.Helper()
		entries, err := deps.WarehouseRepo.LoadClanWarehouseHistory(t.Context(), clan.ClanID)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range entries {
			out = append(out, fmt.Sprint(e.Type, e.ItemName, e.ItemCount))
		}
		return strings.Join(out, " ")
	}
	// try 先讓資料庫的 table 寫不進去做一次，確定什麼都沒變；修好後再做一次，回傳客戶端看到的背包變動
	try := func(table string, op byte, orders ...int32) string {
		t.Helper()
		s.OpenClanWarehouse(sess, p, 9000)
		drainSkillTestPackets(sess)
		before, past := holdings(p), history()
		restore := failOn(t, db, table, "INSERT OR UPDATE OR DELETE")
		s.HandleWarehouseOp(sess, dwords(orders...), op, len(orders)/2, p)
		restore()
		if got := holdings(p); got != before || history() != past {
			t.Fatalf("%s 寫不進去：原本 %s，變成 %s，歷史 %s", table, before, got, history())
		}
		if news := bagNews(drainSkillTestPackets(sess)); news != "" {
			t.Fatalf("%s 寫不進去，客戶端卻看到 %s", table, news)
		}
		s.OpenClanWarehouse(sess, p, 9000)
		drainSkillTestPackets(sess)
		s.HandleWarehouseOp(sess, dwords(orders...), op, len(orders)/2, p)
		return bagNews(drainSkillTestPackets(sess))
	}

	news := try("clan_warehouse_history", opClanDeposit, potion.ObjectID, 5, dagger.ObjectID, 1, strong.ObjectID, 3)
	if want := fmt.Sprintf("=%d -%d =%d", potion.ObjectID, dagger.ObjectID, strong.ObjectID); news != want {
		t.Errorf("放三種：客戶端看到 %s，應為 %s", news, want)
	}
	if got := stored(t, deps, clan.ClanName, handler.WhTypeClan); len(got) != 3 || got[itemPotion][0] != 25 || got[itemStrongPotion][0] != 3 || len(got[itemDagger]) != 1 {
		t.Errorf("倉庫裡 %v", got)
	}

	s.OpenClanWarehouse(sess, p, 9000)
	news = try("character_items", opClanWithdraw, cached(p, itemPotion).TempObjID, 25, cached(p, itemDagger).TempObjID, 1, cached(p, itemStrongPotion).TempObjID, 2)
	// 手續費收了三次，金幣只要說一次
	if want := fmt.Sprintf("=%d =%d +%d =%d", adena.ObjectID, potion.ObjectID, dagger.ObjectID, strong.ObjectID); news != want {
		t.Errorf("領三種：客戶端看到 %s，應為 %s", news, want)
	}
	if total(p, itemPotion) != 50 || total(p, itemDagger) != 1 || total(p, itemStrongPotion) != 7 || total(p, world.AdenaItemID) != 10 {
		t.Errorf("領完背包 %s", holdings(p))
	}
	if got := stored(t, deps, clan.ClanName, handler.WhTypeClan); len(got) != 1 || got[itemStrongPotion][0] != 1 {
		t.Errorf("領完倉庫裡 %v", got)
	}
	name := func(id int32) string { return deps.Items.Get(id).Name }
	want := fmt.Sprintf("1%s2 1%s1 1%s25 0%s3 0%s1 0%s5 0%s20", name(itemStrongPotion), name(itemDagger), name(itemPotion),
		name(itemStrongPotion), name(itemDagger), name(itemPotion), name(itemPotion))
	if got := history(); got != want {
		t.Errorf("歷史 %s，應為 %s", got, want)
	}
}

// 同一次裡重複指定同一樣道具，合起來也只搬實際有的數量。
func TestWarehouseVisitMergesRepeatedOrders(t *testing.T) {
	s, deps, _ := newWarehouseDB(t)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	potion := give(t, deps, p, itemPotion, 50).ObjectID
	drainSkillTestPackets(sess)
	s.HandleWarehouseOp(sess, dwords(potion, 20, potion, 15, potion, 99, potion, 1), opDeposit, 4, p)
	if news := bagNews(drainSkillTestPackets(sess)); news != fmt.Sprint("-", potion) || total(p, itemPotion) != 0 || cached(p, itemPotion).Count != 50 {
		t.Fatalf("放完：客戶端看到 %s，%s", news, holdings(p))
	}
	if got := stored(t, deps, "甲", handler.WhTypePersonal)[itemPotion]; len(got) != 1 || got[0] != 50 {
		t.Fatalf("倉庫要只有一疊五十個：%v", got)
	}

	give(t, deps, p, world.AdenaItemID, 100)
	row := cached(p, itemPotion).TempObjID
	s.HandleWarehouseOp(sess, dwords(row, 10, row, 15, row, 99, row, 1), opWithdraw, 4, p)
	if total(p, itemPotion) != 50 || total(p, world.AdenaItemID) != 10 || len(p.WarehouseItems) != 0 || len(stored(t, deps, "甲", handler.WhTypePersonal)) != 0 {
		t.Fatalf("領完：%s", holdings(p))
	}
}

// 身上的金幣剛好付完手續費，又從倉庫領出金幣：客戶端要看到舊的那疊不見、新的一疊進來。
func TestWarehouseFeeUsesUpTheLastCoins(t *testing.T) {
	s, deps, db := newWarehouseDB(t)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	coins, potion := give(t, deps, p, world.AdenaItemID, 1030).ObjectID, give(t, deps, p, itemPotion, 5).ObjectID
	s.HandleWarehouseOp(sess, dwords(coins, 1000, potion, 5), opDeposit, 2, p)
	orders := []int32{cached(p, world.AdenaItemID).TempObjID, 1000, cached(p, itemPotion).TempObjID, 5}
	before := holdings(p)
	restore := failOn(t, db, "warehouse_items", "DELETE")
	s.HandleWarehouseOp(sess, dwords(orders...), opWithdraw, 2, p)
	restore()
	if got := holdings(p); got != before {
		t.Fatalf("領不出來時要還原成 %s，卻是 %s", before, got)
	}
	drainSkillTestPackets(sess)
	s.HandleWarehouseOp(sess, dwords(orders...), opWithdraw, 2, p)
	want := fmt.Sprintf("-%d +%d +%d", coins, p.Inv.FindByItemID(world.AdenaItemID).ObjectID, p.Inv.FindByItemID(itemPotion).ObjectID)
	if news := bagNews(drainSkillTestPackets(sess)); news != want || total(p, world.AdenaItemID) != 970 || total(p, itemPotion) != 5 {
		t.Fatalf("客戶端看到 %s，應為 %s；%s", news, want, holdings(p))
	}

	// 領出來的金幣馬上又付掉：客戶端不用看到它，只會看到原本那疊不見
	coins, potion = p.Inv.FindByItemID(world.AdenaItemID).ObjectID, p.Inv.FindByItemID(itemPotion).ObjectID
	s.HandleWarehouseOp(sess, dwords(coins, 30, potion, 5), opDeposit, 2, p)
	p.Inv.FindByItemID(world.AdenaItemID).Count = 30
	orders = []int32{cached(p, world.AdenaItemID).TempObjID, 30, cached(p, itemPotion).TempObjID, 5}
	drainSkillTestPackets(sess)
	s.HandleWarehouseOp(sess, dwords(orders...), opWithdraw, 2, p)
	want = fmt.Sprintf("-%d +%d", coins, p.Inv.FindByItemID(itemPotion).ObjectID)
	if news := bagNews(drainSkillTestPackets(sess)); news != want || total(p, world.AdenaItemID) != 0 || total(p, itemPotion) != 5 {
		t.Fatalf("客戶端看到 %s，應為 %s；%s", news, want, holdings(p))
	}
}
