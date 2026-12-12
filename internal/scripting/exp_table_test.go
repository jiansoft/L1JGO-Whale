package scripting

import (
	"testing"

	"go.uber.org/zap"
)

// 對齊 Java ExpTable：等級上限 99，51 級以上不可卡在 50。
func TestExpTableSupportsLevelAbove50LikeJava(t *testing.T) {
	engine, err := NewEngine("../../scripts", zap.NewNop())
	if err != nil {
		t.Fatalf("建立 Lua engine 失敗: %v", err)
	}
	t.Cleanup(engine.Close)

	cases := []struct {
		level int
		exp   int
	}{
		{50, 55810962},
		{51, 91876054},   // Java 0x579ead6
		{52, 127941146},  // Java 0x7a03a1a
		{99, 1823000470}, // Java 0x6ca8c796
	}
	for _, c := range cases {
		if got := engine.ExpForLevel(c.level); got != c.exp {
			t.Fatalf("ExpForLevel(%d)=%d want=%d", c.level, got, c.exp)
		}
		if got := engine.LevelFromExp(c.exp); got != c.level {
			t.Fatalf("LevelFromExp(%d)=%d want=%d", c.exp, got, c.level)
		}
		if got := engine.LevelFromExp(c.exp - 1); got != c.level-1 {
			t.Fatalf("LevelFromExp(%d)=%d want=%d", c.exp-1, got, c.level-1)
		}
	}

	// MAX_EXP（Java 0x6ecf16da）仍封頂 99 級
	if got := engine.LevelFromExp(1859065562); got != 99 {
		t.Fatalf("LevelFromExp(MAX_EXP)=%d want=99", got)
	}
}
