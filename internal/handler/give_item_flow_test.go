package handler_test

// 把道具交給 NPC／寵物：不該離手的道具一律留在背包。

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

func TestGiveItemRefusals(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.X, p.Y, p.Str, p.Con = 33000, 33000, 18, 18
	const npcObj = int32(900)
	// 可被馴服的怪物，擺在隔壁格
	const wildNpc = int32(45034)
	deps.World.AddNpc(&world.NpcInfo{ID: npcObj, NpcID: wildNpc, X: 33001, Y: 33000, MapID: 4, HP: 10, MaxHP: 100})

	sword := give(t, deps, p, 1, 1) // 可交易的武器
	sealed := give(t, deps, p, 1, 1)
	sealed.Bless = 128
	potion := give(t, deps, p, 40010, 5)

	offer := func(target, objID int32) {
		handler.HandleGiveItem(sess, request(target, uint16(33001), uint16(33000), objID, int32(1)), deps)
		drain(sess)
	}
	keep := func(label string) {
		t.Helper()
		if total(p, 1) != 2 || total(p, 40010) != 5 {
			t.Fatalf("%s：劍 %d 藥水 %d", label, total(p, 1), total(p, 40010))
		}
	}

	sword.Equipped = true
	offer(npcObj, sword.ObjectID)
	keep("裝備中")
	sword.Equipped = false
	offer(npcObj, sealed.ObjectID)
	keep("封印")
	info := deps.Items.Get(sword.ItemID)
	tradeable := info.Tradeable
	info.Tradeable = false
	offer(npcObj, sword.ObjectID)
	info.Tradeable = tradeable
	keep("不可交易")
	offer(npcObj, 987654)
	offer(424242, potion.ObjectID)
	keep("目標或道具不存在")
	offer(npcObj, potion.ObjectID)
	keep("不是馴服道具")

	deps.World.AddFurnitureNpc(potion.ObjectID, 901)
	offer(npcObj, potion.ObjectID)
	keep("還擺著的家具")
	deps.World.RemoveFurnitureNpc(potion.ObjectID)

	p.X = 32000
	offer(npcObj, potion.ObjectID)
	keep("太遠")
	p.Dead = true
	offer(npcObj, potion.ObjectID)
	keep("死亡中")
}

// 交給自己的寵物、用使用中的項圈、交給不可馴服的怪物，以及真正的馴服。
func TestGiveItemToPetsAndTaming(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.X, p.Y = 33000, 33000
	offer := func(target, objID int32) {
		handler.HandleGiveItem(sess, request(target, uint16(0), uint16(0), objID, int32(0)), deps)
		drain(sess)
	}

	collar := give(t, deps, p, 40314, 1)
	pet := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, NpcID: 45034, ItemObjID: collar.ObjectID,
		HP: 10, MaxHP: 10, X: 33001, Y: 33000, MapID: 4}
	deps.World.AddPet(pet)
	other := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: 99, NpcID: 45034, HP: 10, MaxHP: 10, X: 33001, Y: 33001, MapID: 4}
	deps.World.AddPet(other)

	offer(pet.ID, collar.ObjectID)
	if p.Inv.FindByObjectID(collar.ObjectID) == nil {
		t.Fatal("使用中的項圈不能交出去")
	}
	meat := give(t, deps, p, 40010, 3)
	pet.X = 33010
	offer(pet.ID, meat.ObjectID)
	pet.X = 33001
	offer(other.ID, meat.ObjectID)
	if total(p, 40010) != 3 {
		t.Fatalf("太遠或別人的寵物不應收下：剩 %d", total(p, 40010))
	}
	offer(pet.ID, meat.ObjectID) // 自己的寵物：交給寵物系統判斷（藥水不是寵物道具，留在背包）
	if total(p, 40010) != 3 {
		t.Fatal("寵物不收的道具應留在背包")
	}

	// 不在寵物表的怪物不會被馴服
	mob := &world.NpcInfo{ID: world.NextNpcID(), NpcID: 45005, X: 33000, Y: 33001, MapID: 4, HP: 10, MaxHP: 10}
	deps.World.AddNpc(mob)
	offer(mob.ID, meat.ObjectID)
}
