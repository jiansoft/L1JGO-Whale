package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

type resetSpy struct{ calls []string }

func (s *resetSpy) Start(*l1net.Session, *world.PlayerInfo) { s.calls = append(s.calls, "start") }
func (s *resetSpy) ResetStage1(*l1net.Session, *world.PlayerInfo, int16, int16, int16, int16, int16, int16) {
	s.calls = append(s.calls, "stage1")
}
func (s *resetSpy) ResetStage2(*l1net.Session, *world.PlayerInfo, byte) {
	s.calls = append(s.calls, "stage2")
}
func (s *resetSpy) ResetStage2Finish(*l1net.Session, *world.PlayerInfo, byte) {
	s.calls = append(s.calls, "finish")
}
func (s *resetSpy) ResetStage3(*l1net.Session, *world.PlayerInfo, int16, int16, int16, int16, int16, int16) {
	s.calls = append(s.calls, "stage3")
}

type innSpy struct {
	handler.InnManager
	rented []int32
}

func (s *innSpy) RentRoom(_ *l1net.Session, _ *world.PlayerInfo, _, _ int32, amount int32) {
	s.rented = append(s.rented, amount)
}

// TestCharResetAndInnPacketGuards 確認封包處理層的前置條件。
func TestCharResetAndInnPacketGuards(t *testing.T) {
	deps := newFlowDeps(t)
	reset, inn := &resetSpy{}, &innSpy{}
	deps.CharReset, deps.Inn = reset, inn
	p, sess := newPlayer(t, deps, 1, "甲")

	six := []any{byte(1), byte(1), byte(1), byte(1), byte(1), byte(1)}
	send := func() {
		handler.HandleCharReset(sess, request(append([]any{byte(1)}, six...)...), deps)
		handler.HandleCharReset(sess, request(byte(2), byte(0)), deps)
		handler.HandleCharReset(sess, request(byte(2), byte(8), byte(1)), deps)
		handler.HandleCharReset(sess, request(append([]any{byte(3)}, six...)...), deps)
	}
	send()
	if len(reset.calls) != 0 {
		t.Fatalf("未在重置狀態卻處理了 %v", reset.calls)
	}
	p.InCharReset = true
	send()
	if len(reset.calls) != 4 {
		t.Fatalf("呼叫=%v", reset.calls)
	}

	const innNpc = int32(70012)
	deps.World.AddNpc(&world.NpcInfo{ID: 700, NpcID: innNpc, MapID: 4, X: p.X, Y: p.Y})
	rent := func(amount int32) {
		handler.HandleInnRental(sess, request(int32(700), amount, byte(0), "inn"), p, deps)
	}
	rent(1) // 沒有先和旅館對話
	p.PendingInnNpcObjID = 700
	rent(0)
	p.PendingInnNpcObjID = 700
	rent(-5)
	p.PendingInnNpcObjID = 700
	rent(2)
	rent(2) // 暫存只用一次
	if len(inn.rented) != 1 || inn.rented[0] != 2 {
		t.Fatalf("租房=%v", inn.rented)
	}
}
