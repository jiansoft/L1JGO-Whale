package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 對齊 Java deathPenalty：49 級以上扣「下一級所需經驗」的 5%。
func TestDeathExpPenaltyUsesJavaNeedExpRate(t *testing.T) {
	ws := world.NewState()
	player := newDeathTombPlayer(t, 1)
	player.Level = 52
	player.Exp = 140_000_000 // 52 級門檻 127,941,146 之上
	ws.AddPlayer(player)

	NewDeathSystem(newDeathTombDeps(t, ws, false)).KillPlayer(player, "測試")

	// needExp(52→53) = 36,065,092；×5% = 1,803,254
	if want := int32(140_000_000 - 1_803_254); player.Exp != want {
		t.Fatalf("Exp=%d want=%d", player.Exp, want)
	}
	if player.Level != 52 {
		t.Fatalf("未跌破門檻不應降級 Level=%d", player.Level)
	}
}

// 對齊 Java onChangeExp → levelDown：扣完低於當前等級門檻即降級並扣 HP/MP 上限。
func TestDeathExpPenaltyLevelsDownLikeJava(t *testing.T) {
	ws := world.NewState()
	player := newDeathTombPlayer(t, 1)
	player.Level = 52
	player.Exp = 127_941_146 + 100 // 剛過 52 級門檻
	ws.AddPlayer(player)

	NewDeathSystem(newDeathTombDeps(t, ws, false)).KillPlayer(player, "測試")

	if player.Level != 51 {
		t.Fatalf("經驗跌破 52 級門檻應降為 51 級，Level=%d Exp=%d", player.Level, player.Exp)
	}
	if player.MaxHP >= 500 || player.MaxMP > 200 {
		t.Fatalf("降級應扣 HP/MP 上限 MaxHP=%d MaxMP=%d", player.MaxHP, player.MaxMP)
	}
	if !player.Dirty {
		t.Fatal("降級後應標記存檔")
	}
}

// 1~10 級不扣經驗（Java deathPenalty）。
func TestDeathExpPenaltySkipsLowLevel(t *testing.T) {
	ws := world.NewState()
	player := newDeathTombPlayer(t, 1)
	player.Level = 10
	player.Exp = 10_100
	ws.AddPlayer(player)

	NewDeathSystem(newDeathTombDeps(t, ws, false)).KillPlayer(player, "測試")

	if player.Exp != 10_100 || player.Level != 10 {
		t.Fatalf("10 級以下不應扣經驗 Exp=%d Level=%d", player.Exp, player.Level)
	}
}

// 舊版直線公式存下的 52 級角色（經驗低於新表門檻）不可因為打怪或死亡被打回 50 級。
func TestLegacyExpBelowThresholdDoesNotDropLevels(t *testing.T) {
	ws := world.NewState()
	deps := newDeathTombDeps(t, ws, false)

	player := newDeathTombPlayer(t, 1)
	player.Level, player.Exp = 52, 75_881_878
	ws.AddPlayer(player)

	addExp(player, 1000, deps)
	if player.Level != 52 || player.Exp != 127_941_146+1000 {
		t.Fatalf("加經驗後 Level=%d Exp=%d", player.Level, player.Exp)
	}

	// 死亡仍照 Java 扣經驗：從門檻扣完會降一級，但不可一次掉到 50
	player.Exp = 75_881_878
	applyDeathExpPenalty(player, deps)
	if player.Level != 51 {
		t.Fatalf("死亡後 Level=%d want=51", player.Level)
	}
}
