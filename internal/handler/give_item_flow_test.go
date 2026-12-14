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
	offer(npcObj, 987654)
	offer(424242, potion.ObjectID)
	keep("目標或道具不存在")
	offer(npcObj, potion.ObjectID)
	keep("不是馴服道具")

	p.X = 32000
	offer(npcObj, potion.ObjectID)
	keep("太遠")
	p.Dead = true
	offer(npcObj, potion.ObjectID)
	keep("死亡中")
}
