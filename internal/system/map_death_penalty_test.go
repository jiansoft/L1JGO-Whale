package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 沒有死亡懲罰的地圖不扣經驗、不算 PK、不掉落（Java: L1PcInstance.Death.run）。
func TestMapDeathPenalty(t *testing.T) {
	for _, tt := range []struct {
		name    string
		mapID   int16
		penalty bool
	}{
		{"安塔瑞斯棲息地", 1005, true},
		{"死亡競賽", 5153, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newFullWorld(t)
			pvp := w.deps.PvP.(*PvPSystem)
			killer, victim := w.player(t, 1, "兇手"), w.player(t, 2, "死者")
			for _, p := range []*world.PlayerInfo{killer, victim} {
				w.deps.World.UpdatePosition(p.SessionID, p.X, p.Y, tt.mapID, 0)
			}
			victim.Exp = int32(w.deps.Scripting.ExpForLevel(int(victim.Level))) + 1000

			pvp.processPKKill(killer, victim)
			if got := killer.PKCount == 1 && killer.Lawful < 0 && killer.WantedTicks > 0; got != tt.penalty {
				t.Errorf("PK 次數 %d 正義值 %d 通緝 %d", killer.PKCount, killer.Lawful, killer.WantedTicks)
			}

			// 正義值最低時一次有五成機率掉落
			victim.Lawful = -32768
			victim.Inv.AddItem(40010, 1, "治癒藥水", 0, 0, false, 1)
			for range 60 {
				pvp.processPKKill(killer, victim)
				w.drain()
			}
			if dropped := len(victim.Inv.Items) == 0; dropped != tt.penalty {
				t.Errorf("掉落=%v，應為 %v", dropped, tt.penalty)
			}

			exp := victim.Exp
			w.deps.Death.KillPlayer(victim)
			if lost := victim.Exp < exp; lost != tt.penalty || !victim.Dead {
				t.Errorf("扣經驗=%v（%d → %d），應為 %v", lost, exp, victim.Exp, tt.penalty)
			}
		})
	}
}
