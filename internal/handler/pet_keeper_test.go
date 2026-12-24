package handler_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// petKeeperSpy 記錄保管所收到的要求。
type petKeeperSpy struct {
	handler.PetLifecycleManager
	calls     []string
	withdrawn []int32
}

func (s *petKeeperSpy) DepositPets(*world.PlayerInfo) { s.calls = append(s.calls, "deposit") }
func (s *petKeeperSpy) OpenPetList(_ *l1net.Session, _ *world.PlayerInfo, npcObjID int32) {
	s.calls = append(s.calls, "list")
}
func (s *petKeeperSpy) WithdrawPets(_ *l1net.Session, _ *world.PlayerInfo, collars []int32) {
	s.withdrawn = append(s.withdrawn, collars...)
}

// 保管所的對話頁顯示費用，寄放與領取的按鈕各有動作；領取要在保管所旁邊。
func TestPetKeeperPackets(t *testing.T) {
	deps := newServerDeps(t)
	spy := &petKeeperSpy{}
	deps.PetLife = spy
	p, sess := newPlayer(t, deps, 1, "甲")
	npc := npcAt(deps, 7400, 70544, "L1Merchant", p) // 迪克

	handler.HandleNpcTalk(sess, request(npc.ID), deps)
	if pk := drain(sess); !contains(pk, packet.S_OPCODE_HYPERTEXT, []byte("dick1\x00\x01\x00\x01\x00115\x00")) {
		t.Fatalf("對話頁應帶領取費用：%v", pk)
	}
	for _, action := range []string{"depositnpc", "withdrawnpc"} {
		handler.HandleNpcAction(sess, request(npc.ID, action), deps)
	}
	if got := strings.Join(spy.calls, ","); got != "deposit,list" {
		t.Fatalf("按鈕動作=%s", got)
	}

	withdraw := func(count uint16) {
		handler.HandleBuySell(sess, request(npc.ID, byte(12), count, int32(101), int32(1), int32(102), int32(0), int32(103), int32(1)), deps)
	}
	withdraw(3)
	if !slices.Equal(spy.withdrawn, []int32{101, 103}) {
		t.Fatalf("數量 0 的不領：%v", spy.withdrawn)
	}
	spy.withdrawn = nil
	withdraw(101)
	p.X += 6
	withdraw(3)
	p.X -= 6
	p.MapID++
	withdraw(3)
	deps.World.RemoveNpc(npc.ID)
	withdraw(3)
	if len(spy.withdrawn) != 0 {
		t.Fatalf("筆數不合理、太遠、不同地圖或沒有保管所時不能領：%v", spy.withdrawn)
	}
}
