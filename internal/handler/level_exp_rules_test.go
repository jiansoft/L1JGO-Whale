package handler

import (
	"testing"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

type fakeExpCombat struct {
	CombatQueue
	gained int32
}

func (f *fakeExpCombat) AddExp(_ *world.PlayerInfo, exp int32) { f.gained += exp }

func newLevelRuleDeps(t *testing.T) *Deps {
	t.Helper()
	engine, err := scripting.NewEngine("../../scripts", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	return &Deps{Scripting: engine, Config: &config.Config{}, Log: zap.NewNop()}
}

func TestLevelDownExceeded(t *testing.T) {
	tests := []struct {
		name             string
		rangeCfg         int
		highLevel, level int16
		want             bool
	}{
		{name: "關閉時不檢查", highLevel: 60, level: 1},
		{name: "未達容忍範圍", rangeCfg: 5, highLevel: 60, level: 56},
		{name: "剛好達到", rangeCfg: 5, highLevel: 60, level: 55, want: true},
		{name: "超過", rangeCfg: 5, highLevel: 60, level: 40, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps := newLevelRuleDeps(t)
			deps.Config.Gameplay.LevelDownRange = tt.rangeCfg
			if got := LevelDownExceeded(tt.highLevel, tt.level, deps); got != tt.want {
				t.Fatalf("LevelDownExceeded=%v want %v", got, tt.want)
			}
		})
	}
}

// 對齊 Java resExp：45 級以下回復下一級所需經驗的 5%，49 級以上 2.5%。
func TestCalcResExpMatchesJava(t *testing.T) {
	deps := newLevelRuleDeps(t)
	// needExp(52→53) = 36,065,092
	if got, want := deps.Scripting.CalcResExp(52), 36_065_092*25/1000; got != want {
		t.Fatalf("CalcResExp(52)=%d want %d", got, want)
	}
	if got := deps.Scripting.CalcResExp(99); got != 0 {
		t.Fatalf("滿等不應回復經驗 got=%d", got)
	}
	tests := []struct {
		level, lawful, want int
	}{
		{level: 30, lawful: -1, want: 30 * 30 * 100},
		{level: 30, lawful: 0, want: 30 * 30 * 50},
		{level: 52, lawful: -100, want: 52 * 52 * 200},
		{level: 52, lawful: 32767, want: 52 * 52 * 100},
	}
	for _, tt := range tests {
		if got := deps.Scripting.CalcResExpCost(tt.level, tt.lawful); got != tt.want {
			t.Fatalf("CalcResExpCost(%d,%d)=%d want %d", tt.level, tt.lawful, got, tt.want)
		}
	}
}

func TestRestoreDeathExpOnlyOnce(t *testing.T) {
	deps := newLevelRuleDeps(t)
	combat := &fakeExpCombat{}
	deps.Combat = combat
	player := &world.PlayerInfo{Level: 52, ExpRes: 1, GresValid: true}

	restoreDeathExp(player, deps)

	if want := int32(deps.Scripting.CalcResExp(52)); combat.gained != want {
		t.Fatalf("回復經驗=%d want %d", combat.gained, want)
	}
	if player.ExpRes != 0 || player.GresValid || !player.Dirty {
		t.Fatalf("回復後應清除標記 ExpRes=%d GresValid=%v Dirty=%v", player.ExpRes, player.GresValid, player.Dirty)
	}
	// 標記清掉後再按一次 NPC 不會再給
	handleExpRecoveryYesNo(nil, player, true, deps)
	if want := int32(deps.Scripting.CalcResExp(52)); combat.gained != want {
		t.Fatalf("重複回復經驗 gained=%d", combat.gained)
	}
}

func TestApplyLevelRulesTracksHighLevel(t *testing.T) {
	deps := newLevelRuleDeps(t)
	player := &world.PlayerInfo{Level: 30, HighLevel: 20, MapID: 4}

	ApplyLevelRules(player, true, deps)
	if player.HighLevel != 30 {
		t.Fatalf("HighLevel=%d want 30", player.HighLevel)
	}
	player.Level = 25
	ApplyLevelRules(player, false, deps)
	if player.HighLevel != 30 {
		t.Fatalf("降級不應降低 HighLevel，got %d", player.HighLevel)
	}
}
