package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
)

// 浮標要落在角色面向的前方，方向與移動相同（朝向 0 為北，y 減少）。
func TestFishingCastsInFrontOfPlayer(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	pole := give(t, w.deps, p, 41293, 1)
	front := [8][2]int32{{0, -1}, {1, -1}, {1, 0}, {1, 1}, {0, 1}, {-1, 1}, {-1, 0}, {-1, -1}}
	for h, d := range front {
		p.Heading, p.Fishing = int16(h), false
		w.deps.Fishing.StartFishing(p, pole)
		dx, dy := p.FishX-p.X, p.FishY-p.Y
		if dx*d[0] < 0 || dy*d[1] < 0 || (d[0] == 0) != (dx == 0) || (d[1] == 0) != (dy == 0) {
			t.Errorf("朝向 %d：浮標偏移 (%d,%d)，應朝 (%d,%d)", h, dx, dy, d[0], d[1])
		}
		if x, y := handler.HeadingOffset(int16(h)); x != d[0] || y != d[1] {
			t.Errorf("HeadingOffset(%d)=(%d,%d)", h, x, y)
		}
		w.drain()
	}
}
