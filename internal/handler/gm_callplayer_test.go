package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
)

// GM 傳到指定玩家身邊（1～2 格內）；一般玩家用不了，找不到玩家就不動。
func TestHandleCallPlayer(t *testing.T) {
	deps := newFlowDeps(t)
	gm, gmSess := newPlayer(t, deps, 1, "管理員")
	target, _ := newPlayer(t, deps, 2, "目標")
	gm.AccessLevel = 200
	gm.X, gm.Y = target.X+30, target.Y+30

	handler.HandleCallPlayer(gmSess, request("找不到的人"), deps)
	if gm.X != target.X+30 {
		t.Fatal("找不到玩家不該移動")
	}

	handler.HandleCallPlayer(gmSess, request("目標"), deps)
	dx, dy := gm.X-target.X, gm.Y-target.Y
	if dx < -2 || dx > 2 || dy < -2 || dy > 2 || (dx == 0 && dy == 0) {
		t.Fatalf("要傳到目標周圍 1～2 格：dx=%d dy=%d", dx, dy)
	}

	gm.AccessLevel = 0
	gm.X, gm.Y = target.X+30, target.Y+30
	handler.HandleCallPlayer(gmSess, request("目標"), deps)
	if gm.X != target.X+30 {
		t.Fatal("一般玩家不能用")
	}
}
