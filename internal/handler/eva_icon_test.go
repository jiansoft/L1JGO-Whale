package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
)

// 水中呼吸圖示是專用封包（opcode 126）：[C 126][D 角色][H 秒數]。
// 曾誤送成 S_PacketBox（250）子類型 44，客戶端把它當成別的狀態，喝了藥水攻速變慢。
func TestEvaBreathIconPacket(t *testing.T) {
	_, sess := newPlayer(t, newFlowDeps(t), 1, "甲")
	handler.SendEvaBreathIcon(sess, 0x01020304, 7200)
	pk := drain(sess)
	if len(pk) != 1 {
		t.Fatalf("封包數=%d", len(pk))
	}
	want := []byte{packet.S_OPCODE_BLESSOFEVA, 0x04, 0x03, 0x02, 0x01, 7200 & 0xff, 7200 >> 8}
	if len(pk[0]) < len(want) || string(pk[0][:len(want)]) != string(want) {
		t.Fatalf("封包=% x want=% x", pk[0], want)
	}
	if want[0] != 126 {
		t.Fatalf("opcode 應為 126，實際 %d", want[0])
	}
}
