package net

import (
	"slices"
	"testing"
)

func TestOutQueue(t *testing.T) {
	q := NewOutQueue(3)
	if q.Cap() != 3 || q.Len() != 0 || q.Pop() != nil {
		t.Fatal("新的佇列應該是空的")
	}
	if n := q.Push([]byte("a"), []byte("b")); n != 2 {
		t.Fatalf("放了 %d 個", n)
	}
	if n := q.Push([]byte("c"), []byte("d")); n != 1 || q.Len() != 3 {
		t.Fatalf("超過上限的不能放：放了 %d 個", n)
	}
	if n := q.Push([]byte("e")); n != 0 {
		t.Fatalf("滿了還放了 %d 個", n)
	}
	select {
	case <-q.ready:
	default:
		t.Fatal("有東西要叫醒寫出端")
	}
	if got := string(q.Pop()); got != "a" {
		t.Fatalf("先進先出，卻拿到 %q", got)
	}
	var got []string
	for _, p := range q.take(nil) {
		got = append(got, string(p))
	}
	if !slices.Equal(got, []string{"b", "c"}) || q.Len() != 0 {
		t.Fatalf("整批拿走 %v，剩 %d 個", got, q.Len())
	}
}

func TestRecycleDropsLargeBuffers(t *testing.T) {
	small := [][]byte{[]byte("a")}
	if got := recycle(small); len(got) != 0 || cap(got) != 1 || small[0] != nil {
		t.Error("小的留著重用，並放掉封包")
	}
	if recycle(make([][]byte, keepSlots+1)) != nil {
		t.Error("尖峰時長大的要丟掉")
	}
}
