package system

import (
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

// 玩家死亡的日誌要看得出是被誰打死的。
func TestDeathLogNamesTheCause(t *testing.T) {
	tests := []struct {
		name string
		die  func(s *DeathSystem, victim, killer *world.PlayerInfo)
		want string
	}{
		{"怪物", func(s *DeathSystem, v, _ *world.PlayerInfo) { s.KillPlayer(v, "長者") }, "死因=長者"},
		{"玩家", func(s *DeathSystem, v, k *world.PlayerInfo) { s.KillPlayerBy(v, k) }, "死因=玩家 紅人"},
		{"寵物或地面效果", func(s *DeathSystem, v, k *world.PlayerInfo) { s.KillPlayerByEffect(v, k) }, "主人是 紅人"},
		{"主人已經離線", func(s *DeathSystem, v, _ *world.PlayerInfo) { s.KillPlayerByEffect(v, nil) }, "主人是 不明"},
		{"怪物下的毒", func(s *DeathSystem, v, _ *world.PlayerInfo) {
			v.PoisonType, v.PoisonTicksLeft, v.HP = 1, 100, 1
			v.PoisonDmgAmount, v.PoisonDmgIntervalTicks = 50, 1
			s.deps.Death = s
			TickPlayerPoison(v, s.deps)
		}, "死因=中毒"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ws := world.NewState()
			deps := newDeathTombDeps(t, ws, false)
			core, logs := observer.New(zapcore.InfoLevel)
			deps.Log = zap.New(core)
			victim, killer := newDeathTombPlayer(t, 1), newDeathTombPlayer(t, 2)
			killer.Name = "紅人"
			ws.AddPlayer(victim)
			ws.AddPlayer(killer)

			tt.die(NewDeathSystem(deps), victim, killer)

			for _, e := range logs.All() {
				if strings.HasPrefix(e.Message, "玩家死亡") && strings.Contains(e.Message, tt.want) {
					return
				}
			}
			t.Errorf("日誌裡沒有 %q：%v", tt.want, logs.All())
		})
	}
}
