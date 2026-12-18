package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/core/ecs"
	"github.com/l1jgo/server/internal/core/event"
	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/net"
	"go.uber.org/zap"
)

// 各系統註冊到哪個階段，順序錯了 tick 結果就會錯，所以逐一鎖定。
func TestSystemPhases(t *testing.T) {
	for name, tc := range map[string]struct {
		got  coresys.Phase
		want coresys.Phase
	}{
		"boss":      {(&BossSpawnSystem{}).Phase(), coresys.PhaseUpdate},
		"race":      {(&BugBearRaceSystem{}).Phase(), coresys.PhaseUpdate},
		"castle":    {NewCastleWarTickSystem(nil).Phase(), coresys.PhasePostUpdate},
		"cleanup":   {NewCleanupSystem(ecs.NewWorld()).Phase(), coresys.PhaseCleanup},
		"events":    {NewEventDispatchSystem(event.NewBus()).Phase(), coresys.PhasePreUpdate},
		"ground":    {NewGroundItemSystem(nil).Phase(), coresys.PhasePostUpdate},
		"output":    {NewOutputSystem(net.NewSessionStore()).Phase(), coresys.PhaseOutput},
		"party":     {NewPartyRefreshSystem(nil, nil, 1).Phase(), coresys.PhasePostUpdate},
		"persist":   {NewPersistenceSystem(nil, nil, nil, nil, nil, zap.NewNop(), 1).Phase(), coresys.PhasePersist},
		"timespawn": {NewTimeSpawnSystem(nil, nil, nil, nil).Phase(), coresys.PhaseUpdate},
	} {
		if tc.got != tc.want {
			t.Errorf("%s 階段 %v，要 %v", name, tc.got, tc.want)
		}
	}
}

func TestTrivialSystemUpdates(t *testing.T) {
	NewCleanupSystem(ecs.NewWorld()).Update(time.Second)
	NewEventDispatchSystem(event.NewBus()).Update(time.Second)
	NewOutputSystem(net.NewSessionStore()).Update(time.Second)
	NewTimeSpawnSystem(nil, nil, nil, nil).Update(time.Second)

	if got := (&BossSpawnSystem{}).Count(); got != 0 {
		t.Errorf("沒有重生點 Count=%d", got)
	}
	race := &BugBearRaceSystem{}
	for _, id := range []int32{raceManagerCecile, raceManagerParkin, raceManagerPory} {
		if !race.IsManager(id) {
			t.Errorf("%d 是賽跑管理員", id)
		}
	}
	if race.IsManager(1) {
		t.Error("一般 NPC 不是賽跑管理員")
	}
}
