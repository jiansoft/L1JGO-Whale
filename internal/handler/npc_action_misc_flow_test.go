package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// NPC 動作的入口：點自己的寵物交給寵物系統、別人的寵物不理；回覆是非題；太遠的 NPC 不處理；任何動作都關掉即時對話。
func TestNpcActionRouting(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	other, _ := newPlayer(t, deps, 2, "乙")
	act := func(objID int32, action string) {
		handler.HandleNpcAction(sess, request(objID, action), deps)
		drain(sess)
	}

	p.LiveDialog = &world.LiveDialogState{RenderKey: "x"}
	mine := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, X: p.X, Y: p.Y, MapID: p.MapID, HP: 10, MaxHP: 10}
	theirs := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: other.CharID, X: p.X, Y: p.Y, MapID: p.MapID, HP: 10, MaxHP: 10}
	deps.World.AddPet(mine)
	deps.World.AddPet(theirs)
	act(mine.ID, "aggressive")
	if p.LiveDialog != nil {
		t.Fatal("任何 NPC 動作都應關掉即時對話")
	}
	act(theirs.ID, "dismiss")
	if deps.World.GetPet(theirs.ID) == nil {
		t.Fatal("別人的寵物不能操作")
	}

	// 是非題回覆：交易確認的「否」
	p.PendingYesNoType = 252
	act(987654321, "no")
	if p.PendingYesNoType != 0 {
		t.Fatal("是非題回覆後應清除")
	}

	// 太遠的 NPC
	npc := addNpc(t, deps, 70017, p.X+20, p.Y)
	p.MapID = 4
	p.PendingCraftAction = "x"
	act(npc.ID, "buy")
	if p.PendingCraftAction != "" {
		t.Fatal("NPC 動作應清除待處理的製作")
	}
}
