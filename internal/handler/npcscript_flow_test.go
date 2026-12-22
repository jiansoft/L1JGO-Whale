package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// TestNpcScriptCraftThroughPackets 從點選對話、輸入數量到拿到成品走一次封包流程。
func TestNpcScriptCraftThroughPackets(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.Level, p.Str, p.Con = 50, 30, 30
	npc := &world.NpcInfo{ID: 900001, NpcID: 70904, Name: "庫普", X: p.X + 1, Y: p.Y, MapID: p.MapID}
	deps.World.AddNpc(npc)
	const leather, hardLeather = 40405, 40406
	give(t, deps, p, leather, 60)

	// "request hard leather"：皮革 20 → 高級皮革 1，不限 NPC
	handler.HandleNpcAction(sess, request(npc.ID, "request hard leather"), deps)
	if !contains(drain(sess), packet.S_OPCODE_INPUTAMOUNT, []byte("hard leather")) {
		t.Fatal("材料夠做多份時應詢問數量")
	}
	handler.HandleHypertextInputResult(sess, request(npc.ID, int32(2), byte(0), "request hard leather"), deps)
	if total(p, hardLeather) != 2 || total(p, leather) != 20 {
		t.Fatalf("高級皮革=%d 皮革=%d", total(p, hardLeather), total(p, leather))
	}
	if !contains(drain(sess), packet.S_OPCODE_HYPERTEXT, le32(npc.ID)) {
		t.Fatal("製作後應關閉對話視窗")
	}
}

// TestGatedTeleportNeedsMaterials 傲慢之塔傳送師 81297 必須收移動傳送的材料才放行。
func TestGatedTeleportNeedsMaterials(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.Level, p.Str, p.Con = 60, 60, 60
	npc := &world.NpcInfo{ID: 900001, NpcID: 81297, X: p.X + 1, Y: p.Y, MapID: p.MapID}
	deps.World.AddNpc(npc)

	handler.HandleNpcAction(sess, request(npc.ID, "a"), deps)
	if p.MapID != 4 || !contains(drain(sess), packet.S_OPCODE_HYPERTEXT, []byte("adenshadow2")) {
		t.Fatalf("沒有材料不可傳送: 地圖=%d", p.MapID)
	}
	give(t, deps, p, 41158, 10)
	handler.HandleNpcAction(sess, request(npc.ID, "a"), deps)
	if p.MapID != 110 || total(p, 41158) != 0 {
		t.Fatalf("地圖=%d 剩餘材料=%d", p.MapID, total(p, 41158))
	}
}

// TestTreasureBoxThroughUseItem 雙擊寶箱後拿到內容物。
func TestTreasureBoxThroughUseItem(t *testing.T) {
	deps := newItemDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.Level, p.Str, p.Con = 50, 60, 60
	box := give(t, deps, p, 40570, 1)
	handler.HandleUseItem(sess, request(box.ObjectID), deps)
	if total(p, 40570) != 0 || total(p, 20051) != 1 || total(p, 40228) != 1 {
		t.Fatalf("箱=%d 內容=%d,%d", total(p, 40570), total(p, 20051), total(p, 40228))
	}
}
