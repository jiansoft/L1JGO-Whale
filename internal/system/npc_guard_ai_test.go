package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/world"
)

func TestNpcGuardSearchTargetSkipsDifferentShowWantedPlayerLikeJava(t *testing.T) {
	ws := world.NewState()
	addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 1,
		Session:   newSkillTestSession(t, 1),
		CharID:    1001,
		Name:      "other_show_wanted",
		X:         101,
		Y:         100,
		MapID:     900,
		ShowID:    8,
		HP:        1000,
		MaxHP:     1000,
		LastPK:    new(time.Now()),
	})
	addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 2,
		Session:   newSkillTestSession(t, 2),
		CharID:    1002,
		Name:      "same_show_clean",
		X:         102,
		Y:         100,
		MapID:     900,
		ShowID:    3,
		HP:        1000,
		MaxHP:     1000,
	})
	guard := &world.NpcInfo{
		ID:         2001,
		Impl:       "L1Guard",
		Name:       "guard",
		X:          100,
		Y:          100,
		MapID:      900,
		ShowID:     3,
		SpawnX:     100,
		SpawnY:     100,
		SpawnMapID: 900,
		HP:         100,
		MaxHP:      100,
		Level:      50,
		STR:        30,
		DEX:        30,
		AtkDmg:     20,
		Ranged:     1,
	}
	ws.AddNpc(guard)
	s := newNpcAILOSTestSystem(t, ws)

	s.tickGuardAI(guard)

	if guard.AggroTarget != 0 {
		t.Fatalf("yiwei L1GuardInstance.searchTarget() 會跳過不同 ShowID 通緝玩家，got AggroTarget=%d", guard.AggroTarget)
	}
}

// 守衛追人之後被牆擋住、走不回崗位時，直接傳送回去；走得回去就用走的。
func TestGuardBehindWallReturnsHome(t *testing.T) {
	ws := world.NewState()
	s := newNpcAILOSTestSystem(t, ws)
	guard := &world.NpcInfo{ID: 2001, Impl: "L1Guard", X: 102, Y: 100, MapID: 900, SpawnX: 100, SpawnY: 100, SpawnMapID: 900, HP: 100, MaxHP: 100}
	ws.AddNpc(guard)
	s.tickGuardAI(guard)
	if guard.X != 101 {
		t.Fatalf("走得回去就用走的，卻到了 X=%d", guard.X)
	}
	guard.MoveTimer = 0
	guard.SpawnX, guard.SpawnY = 105, 98 // 上面沒有路
	ws.UpdateNpcPosition(guard.ID, 105, 100, 0)
	if s.tickGuardAI(guard); guard.X != 105 || guard.Y != 98 {
		t.Errorf("被牆擋住要傳送回崗位，卻在 (%d,%d)", guard.X, guard.Y)
	}
}
