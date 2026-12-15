package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 祝福與詛咒版裝備照原版計算結晶；精煉表沒載入或賣出數量不合理時，道具不可消失。
func TestFireSmithVariantsAndUnavailableTable(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.Str, p.Con = 35, 35
	npc := npcAt(deps, 7203, 70004, "L1Merchant", p)
	refine := func(item int32) {
		handler.HandlePledgeWatch(sess, request(byte(13), int32(7203), item, int32(0)), deps)
		drain(sess)
	}
	sell := func(qty int32, ids ...int32) {
		p.FireSmithNpcObjID = 7203
		values := []any{int32(7203), byte(1), uint16(len(ids))}
		for _, id := range ids {
			values = append(values, id, qty)
		}
		handler.HandleBuySell(sess, request(values...), deps)
		drain(sess)
	}
	variant := func(itemID int32, bless byte) *world.InvItem {
		it := give(t, deps, p, itemID, 1)
		it.Bless, it.EnchantLvl = bless, 9
		return it
	}

	blessed, cursed := variant(100009, 0), variant(200032, 2)
	refine(blessed.ObjectID)
	sell(0, cursed.ObjectID) // 數量 0 視為 1
	if p.Inv.FindByObjectID(blessed.ObjectID) != nil || p.Inv.FindByObjectID(cursed.ObjectID) != nil {
		t.Fatal("祝福與詛咒版裝備應可精煉")
	}
	if total(p, data.FireSmithCrystalItemID) <= 0 {
		t.Fatal("應取得結晶")
	}

	// 表沒載入：精煉、賣出、開列表都不能動到道具
	table := deps.FireCrystals
	deps.FireCrystals = nil
	keep := variant(9, 1)
	before := total(p, data.FireSmithCrystalItemID)
	refine(keep.ObjectID)
	sell(1, keep.ObjectID)
	handler.HandleNpcAction(sess, request(npc.ID, "request firecrystal"), deps)
	drain(sess)
	deps.FireCrystals = table
	sell(1) // 空清單
	if p.Inv.FindByObjectID(keep.ObjectID) == nil || total(p, data.FireSmithCrystalItemID) != before {
		t.Fatal("精煉表沒載入時不可消耗道具")
	}
}
