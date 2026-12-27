package handler

import (
	"testing"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// Ctrl+Q 只有開啟地監限時的時候才列出剩餘時間。
func TestMapTimeListOnlyWhenTimed(t *testing.T) {
	sess := builderSession(t, 1)
	p := &world.PlayerInfo{SessionID: 1, CharID: 1, Name: "甲", Session: sess, MapTimeUsed: map[int]int{2: 9000}}
	deps := &Deps{World: world.NewState(), Config: &config.Config{}}
	deps.World.AddPlayer(p)
	ask := func() int {
		HandleWindows(sess, packet.NewReader([]byte{0, 9}), deps)
		return len(sent(sess))
	}
	if n := ask(); n != 0 {
		t.Errorf("沒有限時，卻送出 %d 個封包", n)
	}
	if deps.Config.Gameplay.DungeonTimeLimit = true; ask() != 1 {
		t.Error("有限時要列出剩餘時間")
	}
}
