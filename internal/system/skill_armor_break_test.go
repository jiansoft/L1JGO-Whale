package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

func TestSkillArmorBreakProbabilityUsesJavaConfiguredChances(t *testing.T) {
	skill := &data.SkillInfo{SkillID: skillArmorBreak}
	for _, tt := range []struct {
		name               string
		attacker, defender int16
		intel, want        int
	}{
		{"攻方等級較高", 51, 50, 18, 60},
		{"攻防等級相同", 50, 50, 18, 40},
		{"攻方等級較低", 49, 50, 18, 20},
		{"智力 25", 51, 50, 25, 62},
		{"智力 45", 51, 50, 45, 73},
	} {
		caster := &world.PlayerInfo{Level: tt.attacker, Intel: int16(tt.intel)}
		if got := playerStatusChance(caster, &world.PlayerInfo{Level: tt.defender, MR: 200}, skill); got != tt.want {
			t.Errorf("%s：對玩家的成功率 %d，應為 %d", tt.name, got, tt.want)
		}
		if got := npcStatusChance(caster, &world.NpcInfo{Level: tt.defender, MR: 200}, skill); got != tt.want {
			t.Errorf("%s：對怪物的成功率 %d，應為 %d", tt.name, got, tt.want)
		}
	}
}
