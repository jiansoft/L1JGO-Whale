package ecs

import (
	"slices"
	"testing"
)

func TestEntityLifecycle(t *testing.T) {
	w := NewWorld()
	store := NewPtrComponentStore[int]()
	w.Registry().Register(store)

	first := w.CreateEntity()
	second := w.CreateEntity()
	value := 7
	store.Set(first, &value)
	if got, ok := store.Get(first); !ok || *got != 7 || !store.Has(first) || store.Len() != 1 {
		t.Fatal("元件讀寫錯誤")
	}

	w.MarkForDestruction(first)
	if !w.Alive(first) {
		t.Fatal("清空佇列前仍應存活")
	}
	w.FlushDestroyQueue()
	if w.Alive(first) || !w.Alive(second) || store.Has(first) {
		t.Fatal("銷毀後應移除實體與元件")
	}

	// 回收的索引換新世代，舊參照不可再生效
	reused := w.CreateEntity()
	if reused.Index() != first.Index() || reused.Generation() != first.Generation()+1 {
		t.Fatalf("reused=%d first=%d", reused, first)
	}
	w.Pool().Destroy(first)
	w.Pool().Destroy(NewEntityID(999, 0))
	if !w.Alive(reused) || w.Alive(NewEntityID(999, 0)) {
		t.Fatal("過期參照不應影響現有實體")
	}
	if !EntityID(0).IsZero() || NewEntityID(1, 0).IsZero() {
		t.Fatal("IsZero 判斷錯誤")
	}
}

func TestQueries(t *testing.T) {
	// 三個 store 大小不同，讓每一種「最小者先走訪」的分支都跑到
	build := func(ids ...EntityID) *PtrComponentStore[int] {
		s := NewPtrComponentStore[int]()
		for _, id := range ids {
			v := int(id)
			s.Set(id, &v)
		}
		return s
	}
	small, mid, big := build(2), build(1, 2), build(1, 2, 3)

	var seen []EntityID
	collect2 := func(id EntityID, _, _ *int) { seen = append(seen, id) }
	collect3 := func(id EntityID, _, _, _ *int) { seen = append(seen, id) }
	check := func(want ...EntityID) {
		t.Helper()
		slices.Sort(seen)
		if !slices.Equal(seen, want) {
			t.Fatalf("seen=%v want %v", seen, want)
		}
		seen = nil
	}

	Each2(mid, big, collect2)
	check(1, 2)
	Each2(big, mid, collect2)
	check(1, 2)
	Each3(small, mid, big, collect3)
	check(2)
	Each3(mid, small, big, collect3)
	check(2)
	Each3(mid, big, small, collect3)
	check(2)

	count := 0
	big.Each(func(EntityID, *int) { count++ })
	if count != 3 {
		t.Fatalf("Each 走訪 %d 個", count)
	}
}
