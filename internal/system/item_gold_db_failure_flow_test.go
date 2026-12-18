package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// 倉庫寫入失敗時，道具留在原處、手續費不收。
func TestWarehouseKeepsItemsWhenDatabaseFails(t *testing.T) {
	db := newFlowDB(t)
	seedFlowChars(t, db, 1)
	deps := newFlowDeps(t)
	deps.WarehouseRepo = persist.NewWarehouseRepo(db)
	deps.Config.Gameplay.WarehousePersonalFee = 30
	s := NewWarehouseSystem(deps)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	give(t, deps, p, world.AdenaItemID, 100)
	dagger := give(t, deps, p, itemDagger, 1)
	potion := give(t, deps, p, itemPotion, 50)
	expect := func(step string, daggers, potions, gold, cachedPotions int32) {
		t.Helper()
		var inWarehouse int32
		if wc := cached(p, itemPotion); wc != nil {
			inWarehouse = wc.Count
		}
		if total(p, itemDagger) != daggers || total(p, itemPotion) != potions || total(p, world.AdenaItemID) != gold || inWarehouse != cachedPotions {
			t.Fatalf("%s：匕首=%d 藥水=%d 金幣=%d 倉庫藥水=%d", step,
				total(p, itemDagger), total(p, itemPotion), total(p, world.AdenaItemID), inWarehouse)
		}
	}
	s.OpenWarehouse(sess, p, 9000, handler.WhTypePersonal)

	restore := failOn(t, db, "warehouse_items", "INSERT")
	s.HandleWarehouseOp(sess, dwords(dagger.ObjectID, 1, potion.ObjectID, 20), opDeposit, 2, p)
	restore()
	expect("新增失敗", 1, 50, 100, 0)

	s.HandleWarehouseOp(sess, dwords(potion.ObjectID, 20), opDeposit, 1, p)
	expect("正常存入", 1, 30, 100, 20)

	restore = failOn(t, db, "warehouse_items", "UPDATE")
	s.HandleWarehouseOp(sess, dwords(potion.ObjectID, 30), opDeposit, 1, p)
	expect("堆疊失敗", 1, 30, 100, 20)
	if rows := stored(t, deps, "甲", handler.WhTypePersonal)[itemPotion]; len(rows) != 1 {
		t.Fatalf("堆疊失敗後倉庫不可多出一列：%v", rows)
	}
	s.HandleWarehouseOp(sess, dwords(cached(p, itemPotion).TempObjID, 5), opWithdraw, 1, p)
	expect("部分領出失敗", 1, 30, 100, 20)
	restore()
	restore = failOn(t, db, "warehouse_items", "DELETE")
	s.HandleWarehouseOp(sess, dwords(cached(p, itemPotion).TempObjID, 20), opWithdraw, 1, p)
	restore()
	expect("全部領出", 1, 30, 100, 20)

	// 讀不到倉庫時不開窗、不接受存入
	good := deps.WarehouseRepo
	deps.WarehouseRepo = persist.NewWarehouseRepo(closedDB(t))
	p.WarehouseItems = nil
	s.OpenWarehouse(sess, p, 9000, handler.WhTypePersonal)
	s.HandleWarehouseOp(sess, dwords(dagger.ObjectID, 1), opDeposit, 1, p)
	p.WarehouseItems, p.WarehouseType = []*world.WarehouseCache{}, handler.WhTypeElf
	s.HandleWarehouseOp(sess, dwords(dagger.ObjectID, 1), opDeposit, 1, p)
	s.SendClanWarehouseHistory(sess, 7)
	deps.WarehouseRepo = good
	if total(p, itemDagger) != 1 {
		t.Fatal("讀取失敗時道具不可消失")
	}
}

// 信件寫入失敗時不收寄信費；刪除、移動失敗時信件留在原處。
func TestMailKeepsGoldAndLettersWhenDatabaseFails(t *testing.T) {
	db := newFlowDB(t)
	deps := newFlowDeps(t)
	deps.MailRepo, deps.CharRepo = persist.NewMailRepo(db), persist.NewCharacterRepo(db)
	deps.Config.Gameplay.MailSendCost, deps.Config.Gameplay.MailMaxPerBox = 50, 10
	s := NewMailSystem(deps)
	a, sa := newFlowPlayer(t, deps, 1, "甲")
	b, sb := newFlowPlayer(t, deps, 2, "乙")
	give(t, deps, a, world.AdenaItemID, 500)

	for _, event := range []string{"INSERT", "SELECT-closed"} {
		var restore func()
		good := deps.MailRepo
		if event == "INSERT" {
			restore = failOn(t, db, "mail", event)
		} else {
			deps.MailRepo = persist.NewMailRepo(closedDB(t))
			restore = func() { deps.MailRepo = good }
		}
		s.SendMail(sa, a, "乙", mailText)
		restore()
		if got := total(a, world.AdenaItemID); got != 500 {
			t.Fatalf("%s 失敗卻扣款：金幣=%d", event, got)
		}
	}
	chars := deps.CharRepo
	deps.CharRepo = persist.NewCharacterRepo(closedDB(t))
	s.SendMail(sa, a, "離線的人", mailText)
	deps.CharRepo = chars
	if got := total(a, world.AdenaItemID); got != 500 {
		t.Fatalf("查不到角色資料卻扣款：金幣=%d", got)
	}

	s.SendMail(sa, a, "乙", mailText)
	got := inbox(t, deps, b, handler.MailTypeNormal)
	if total(a, world.AdenaItemID) != 450 || len(got) != 1 {
		t.Fatalf("正常寄出：金幣=%d 收件=%d", total(a, world.AdenaItemID), len(got))
	}
	id := got[0].ID
	for _, f := range []struct {
		event string
		do    func()
	}{
		{"UPDATE", func() { s.ReadMail(sb, b, id, handler.MailTypeNormal) }},
		{"UPDATE", func() { s.MoveToStorage(sb, b, id, 0x40) }},
		{"DELETE", func() { s.DeleteMail(sb, b, id, 0x30) }},
		{"DELETE", func() { s.BulkDelete(sb, b, 0x60, []int32{id}) }},
	} {
		restore := failOn(t, db, "mail", f.event)
		f.do()
		restore()
		if got := inbox(t, deps, b, handler.MailTypeNormal); len(got) != 1 || got[0].ReadStatus != 0 {
			t.Fatalf("%s 失敗後信件被改動：%+v", f.event, got)
		}
	}
	good := deps.MailRepo
	deps.MailRepo = persist.NewMailRepo(closedDB(t))
	s.OpenMailbox(sb, b, handler.MailTypeNormal)
	s.ReadMail(sb, b, id, handler.MailTypeNormal)
	s.DeleteMail(sb, b, id, 0x30)
	s.MoveToStorage(sb, b, id, 0x40)
	s.BulkDelete(sb, b, 0x60, []int32{id})
	deps.MailRepo = good
	if len(inbox(t, deps, b, handler.MailTypeNormal)) != 1 {
		t.Error("信件不可消失")
	}
}

// 寄信費剛好花光金幣時整疊移除；查無此人照原版收費。
func TestMailFeeRemovesEmptyGoldStack(t *testing.T) {
	s, deps := newMailFlow(t)
	a, sa := newFlowPlayer(t, deps, 1, "甲")
	newFlowPlayer(t, deps, 2, "乙")
	give(t, deps, a, world.AdenaItemID, 100)
	s.SendMail(sa, a, "不存在的人", mailText)
	if total(a, world.AdenaItemID) != 50 {
		t.Fatalf("查無此人：金幣=%d", total(a, world.AdenaItemID))
	}
	s.SendMail(sa, a, "乙", mailText)
	if a.Inv.FindByItemID(world.AdenaItemID) != nil {
		t.Fatal("金幣花光後不可留下數量 0 的疊")
	}
	s.SendMail(sa, a, "乙", mailText)
	if a.Inv.FindByItemID(world.AdenaItemID) != nil {
		t.Fatal("沒有金幣時不可寄出")
	}
}
