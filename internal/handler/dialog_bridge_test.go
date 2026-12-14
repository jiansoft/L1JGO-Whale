package handler

import (
	stdnet "net"
	"testing"

	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// TestDialogTakeItemUpdatesClient 對話扣道具必須通知客戶端，且不可拿走裝備中的道具。
func TestDialogTakeItemUpdatesClient(t *testing.T) {
	client, server := stdnet.Pipe()
	defer func() { _ = client.Close() }()
	sess := l1net.NewSession(server, 1, 8, 64, 0, zap.NewNop())
	defer sess.Close()
	p := &world.PlayerInfo{Session: sess, Inv: world.NewInventory()}
	sent := func() (opcodes []byte) {
		sess.FlushOutput()
		for {
			select {
			case b := <-sess.OutQueue:
				opcodes = append(opcodes, b[0])
			default:
				return opcodes
			}
		}
	}
	has := func(ops []byte, op byte) bool {
		for _, o := range ops {
			if o == op {
				return true
			}
		}
		return false
	}
	adapter := &dialogEffectAdapter{deps: &Deps{}}

	worn := p.Inv.AddItem(100, 1, "劍", 0, 0, false, 1)
	worn.Equipped = true
	if adapter.TakeItem(sess, p, 100, 1) || len(p.Inv.Items) != 1 {
		t.Fatal("裝備中的道具不可拿走")
	}

	stack := p.Inv.AddItem(200, 3, "藥", 0, 0, true, 1)
	if adapter.TakeItem(sess, p, 200, 4) || stack.Count != 3 {
		t.Fatal("數量不足不可扣")
	}
	if !adapter.TakeItem(sess, p, 200, 1) || stack.Count != 2 {
		t.Fatalf("剩 %d", stack.Count)
	}
	if !has(sent(), packet.S_OPCODE_CHANGE_ITEM_USE) {
		t.Fatal("應通知數量變更")
	}
	if !adapter.TakeItem(sess, p, 200, 2) || p.Inv.FindByItemID(200) != nil {
		t.Fatal("應全部扣除")
	}
	if !has(sent(), packet.S_OPCODE_REMOVE_INVENTORY) {
		t.Fatal("應通知移除")
	}
}
