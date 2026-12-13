package event

import (
	"slices"
	"testing"
)

func TestBusDeliversOnNextSwap(t *testing.T) {
	bus := NewBus()
	var got []int32
	Subscribe(bus, func(e PlayerDied) { got = append(got, e.CharID) })

	Emit(bus, PlayerDied{CharID: 1})
	bus.DispatchAll()
	if len(got) != 0 {
		t.Fatal("交換緩衝前不應送達")
	}
	bus.SwapBuffers()
	Emit(bus, PlayerDied{CharID: 2}) // 進下一輪
	bus.DispatchAll()
	bus.SwapBuffers()
	bus.DispatchAll()
	bus.SwapBuffers()
	bus.DispatchAll() // 已清空，不重送
	if !slices.Equal(got, []int32{1, 2}) {
		t.Fatalf("got=%v", got)
	}
}
