package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 防禦低於 -128 時，客戶端的一個位元組裝不下，要送 -128，不能變成正的。
func TestStatusShowsLowestArmorClass(t *testing.T) {
	player, sess := newPlayer(t, &handler.Deps{World: world.NewState()}, 1, "甲")
	for ac, want := range map[int16]int8{10: 10, -127: -127, -129: -128, -200: -128} {
		player.AC = ac
		drain(sess)
		handler.SendPlayerStatus(sess, player)
		packets := drain(sess)
		if len(packets) != 1 {
			t.Fatalf("應該送出一個封包，卻有 %d 個", len(packets))
		}
		r := packet.NewReader(packets[0])
		_, _, _ = r.ReadD(), r.ReadC(), r.ReadD() // 編號、等級、經驗
		for range 6 {
			_ = r.ReadC() // 六項能力
		}
		for range 4 {
			_ = r.ReadD() // 血與魔力
		}
		if got := int8(r.ReadC()); got != want {
			t.Errorf("防禦 %d 顯示成 %d，應該是 %d", ac, got, want)
		}
	}
}
