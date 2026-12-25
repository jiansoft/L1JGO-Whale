package system

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 測試地圖：map 4 的 (33100..33102, 32720)，落在肯特城（castle 1）攻城範圍內。
// x=33100 一般區、33101 安全區、33102 戰鬥區。
const (
	exemptNormalX = 33100
	exemptSafetyX = 33101
	exemptCombatX = 33102
	exemptY       = 32720
)

func newExemptMapData(t *testing.T) *data.MapDataTable {
	t.Helper()
	dir := t.TempDir()
	yml := "maps:\n  - map_id: 4\n    start_x: 33100\n    end_x: 33102\n    start_y: 32720\n    end_y: 32720\n    penalty: true\n"
	if err := os.WriteFile(filepath.Join(dir, "maps.yaml"), []byte(yml), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "4.txt"), []byte("0,16,32\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := data.LoadMapData(filepath.Join(dir, "maps.yaml"), dir)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

type fakeWarCastle struct {
	handler.CastleManager
	war map[int32]bool
}

func (f fakeWarCastle) IsWarNow(id int32) bool { return f.war[id] }

func newExemptDeps(t *testing.T, ws *world.State, warCastle int32) *handler.Deps {
	t.Helper()
	deps := newDeathTombDeps(t, ws, false)
	deps.MapData = newExemptMapData(t)
	castles, err := data.LoadCastleTable("../../data/yaml/castles.yaml")
	if err != nil {
		t.Fatal(err)
	}
	deps.Castles = castles
	deps.Castle = fakeWarCastle{war: map[int32]bool{warCastle: true}}
	return deps
}

func TestPvPDeathExempt(t *testing.T) {
	tests := []struct {
		name      string
		victimX   int32
		killerX   int32
		warCastle int32
		noKiller  bool
		want      bool
	}{
		{name: "一般區被殺照常處罰", victimX: exemptNormalX, killerX: exemptNormalX},
		{name: "安全區被殺免罰", victimX: exemptSafetyX, killerX: exemptNormalX, want: true},
		{name: "戰鬥區被殺免罰", victimX: exemptCombatX, killerX: exemptCombatX, want: true},
		{name: "被怪物殺不適用", victimX: exemptCombatX, noKiller: true},
		{name: "同城攻城戰中照常處罰", victimX: exemptCombatX, killerX: exemptCombatX, warCastle: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps := newExemptDeps(t, world.NewState(), tt.warCastle)
			victim := &world.PlayerInfo{CharID: 1, X: tt.victimX, Y: exemptY, MapID: 4}
			var killer *world.PlayerInfo
			if !tt.noKiller {
				killer = &world.PlayerInfo{CharID: 2, X: tt.killerX, Y: exemptY, MapID: 4}
			}
			if got := PvPDeathExempt(victim, killer, deps); got != tt.want {
				t.Fatalf("PvPDeathExempt=%v want %v", got, tt.want)
			}
		})
	}
}

func TestKillPlayerByInCombatZoneKeepsExp(t *testing.T) {
	ws := world.NewState()
	deps := newExemptDeps(t, ws, 0)
	victim := newDeathTombPlayer(t, 1)
	victim.X, victim.Y = exemptCombatX, exemptY
	victim.Exp = 140_000_000
	killer := newDeathTombPlayer(t, 2)
	killer.X, killer.Y = exemptCombatX, exemptY
	ws.AddPlayer(victim)
	ws.AddPlayer(killer)

	NewDeathSystem(deps).KillPlayerBy(victim, killer)

	if victim.Exp != 140_000_000 {
		t.Fatalf("戰鬥區被玩家打死不應扣經驗 Exp=%d", victim.Exp)
	}
	if victim.ExpRes != 0 || victim.GresValid {
		t.Fatalf("沒扣經驗就不能回復 ExpRes=%d GresValid=%v", victim.ExpRes, victim.GresValid)
	}
}

func TestKillPlayerSetsExpRecovery(t *testing.T) {
	ws := world.NewState()
	deps := newExemptDeps(t, ws, 0)
	victim := newDeathTombPlayer(t, 1)
	victim.X, victim.Y = exemptNormalX, exemptY
	victim.Exp = 140_000_000
	ws.AddPlayer(victim)

	NewDeathSystem(deps).KillPlayer(victim, "測試")

	if victim.Exp >= 140_000_000 {
		t.Fatalf("一般區死亡應扣經驗 Exp=%d", victim.Exp)
	}
	if victim.ExpRes != 1 || !victim.GresValid {
		t.Fatalf("扣經驗後應可回復 ExpRes=%d GresValid=%v", victim.ExpRes, victim.GresValid)
	}
}

func TestDeathInCastleWarKeepsExp(t *testing.T) {
	ws := world.NewState()
	deps := newExemptDeps(t, ws, 1)
	victim := newDeathTombPlayer(t, 1)
	victim.X, victim.Y = exemptNormalX, exemptY
	victim.Exp = 140_000_000
	ws.AddPlayer(victim)

	NewDeathSystem(deps).KillPlayer(victim, "測試")

	if victim.Exp != 140_000_000 {
		t.Fatalf("攻城戰範圍內死亡不應扣經驗 Exp=%d", victim.Exp)
	}
}

func TestNoviceProtected(t *testing.T) {
	tests := []struct {
		name         string
		enabled      bool
		victim, kill int16
		want         bool
	}{
		{name: "未開啟", victim: 10, kill: 50},
		{name: "高等打新手", enabled: true, victim: 10, kill: 21, want: true},
		{name: "差距剛好不保護", enabled: true, victim: 10, kill: 20},
		{name: "超過新手等級", enabled: true, victim: 21, kill: 60},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps := newDeathTombDeps(t, world.NewState(), false)
			deps.Config.Gameplay.NoviceProtection = tt.enabled
			deps.Config.Gameplay.NoviceMaxLevel = 20
			deps.Config.Gameplay.NoviceLevelRange = 10
			victim := &world.PlayerInfo{Level: tt.victim}
			killer := &world.PlayerInfo{Level: tt.kill}
			if got := NoviceProtected(victim, killer, deps); got != tt.want {
				t.Fatalf("NoviceProtected=%v want %v", got, tt.want)
			}
		})
	}
}
