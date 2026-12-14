package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/system"
	"github.com/l1jgo/server/internal/world"
)

func newGMFlow(t *testing.T) (*handler.Deps, *world.PlayerInfo, *l1net.Session) {
	t.Helper()
	deps := newFlowDeps(t)
	deps.ItemCreate = system.NewItemCreateSystem(deps)
	deps.GMCmd = system.NewGMCommandSystem(deps)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.AccessLevel = 200
	return deps, p, sess
}

func TestGMItemAndGoldCommands(t *testing.T) {
	deps, p, sess := newGMFlow(t)
	run := func(cmd string) {
		t.Helper()
		if !handler.HandleGMCommand(sess, p, cmd, deps) {
			t.Fatalf("%q 應視為指令", cmd)
		}
		drain(sess)
	}
	if handler.HandleGMCommand(sess, p, "一般聊天", deps) {
		t.Fatal("非 . 開頭不是指令")
	}
	run(".")
	run(".gold")
	run(".gold abc")
	run(".gold -5")
	run(".gold 500")
	run(".item")
	run(".item 999999999")
	run(".item 40010 7")
	if total(p, world.AdenaItemID) != 500 || total(p, 40010) != 7 {
		t.Fatalf("金=%d 藥水=%d", total(p, world.AdenaItemID), total(p, 40010))
	}
}

// 回歸測試

func TestGMCommandRequiresAccessLevel(t *testing.T) {
	deps, p, sess := newGMFlow(t)
	p.AccessLevel = 0
	handler.HandleGMCommand(sess, p, ".gold 1000000", deps)
	if got := total(p, world.AdenaItemID); got != 0 {
		t.Fatalf("一般玩家拿到 %d 金幣", got)
	}
}
