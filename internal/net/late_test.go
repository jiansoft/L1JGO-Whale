package net

import (
	"slices"
	"testing"

	"go.uber.org/zap"
)

// 先記下來的封包照順序放回當時的位置；佇列放不下的留到下一次，也不會被後來的插隊。
func TestInsertKeepsOrder(t *testing.T) {
	store := NewSessionStore()
	s := &Session{ID: 1, OutQueue: make(chan []byte, 5), log: zap.NewNop()}
	store.Add(s)
	var clock uint64
	var late []Late
	record := func(text string) {
		clock++
		late = append(late, Late{clock, []byte(text)})
	}
	s.Follow(&clock, func() { s.Insert(late); late = nil })
	gathered := 0
	store.Gather = func() { gathered++ }

	s.Send([]byte("a"))
	record("1")
	record("2")
	s.Send([]byte("b"))
	s.Send([]byte("c"))
	record("3")
	s.Send([]byte("d"))
	record("4")
	if !s.Replied() {
		t.Error("有給他本人的封包，要馬上送")
	}
	store.FlushAll() // 一次只放得下 5 個
	record("5")
	s.Send([]byte("e"))
	var got []string
	take := func() {
		for len(s.OutQueue) > 0 {
			got = append(got, string(<-s.OutQueue))
		}
	}
	take()
	store.FlushAll()
	take()
	if want := []string{"a", "1", "2", "b", "c", "3", "d", "4", "5", "e"}; !slices.Equal(got, want) || gathered != 2 {
		t.Fatalf("送出 %v，應該是 %v；分了 %d 次", got, want, gathered)
	}
	if s.Replied() {
		t.Error("都送完了")
	}

	for range 6 { // 只有別人的動作：不急著送，放不下時才排進名單
		record("走")
	}
	if s.catchUp(); s.Replied() {
		t.Error("別人的動作不用馬上送")
	}
	if s.FlushOutput(); !s.Replied() || len(s.outBuf) != 1 {
		t.Errorf("放不下的 %d 個要排隊下次再送", len(s.outBuf))
	}

	s.Follow(nil, nil)
	s.outBuf = nil
	s.closed.Store(true)
	if s.Insert([]Late{{1, []byte("x")}}); len(s.outBuf) != 0 {
		t.Error("已經斷線就不用再放")
	}
}
