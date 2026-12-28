package scripting

import (
	"testing"

	"github.com/l1jgo/server/internal/charcalc"
	"go.uber.org/zap"
)

func TestLevelUpStopsAtClassLimit(t *testing.T) {
	e := NewEngine(zap.NewNop())
	if got := e.CalcLevelUpWithin(1, 18, 10, 30000, 30000, charcalc.InitialBonus{}); got.HP != 0 || got.MP != 0 {
		t.Errorf("已經到職業上限，還加了 %+v", got)
	}
}
