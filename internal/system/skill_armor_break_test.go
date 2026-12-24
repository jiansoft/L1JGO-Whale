package system

import (
	"testing"

	"github.com/l1jgo/server/internal/charcalc"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

func TestSkillArmorBreakProbabilityUsesJavaConfiguredChances(t *testing.T) {
	skill := &data.SkillInfo{SkillID: skillArmorBreak}
	lucky := &world.PlayerInfo{Level: 50, InitBonus: charcalc.InitialBonus{MagicHit: 2}}
	if got := playerStatusChance(lucky, &world.PlayerInfo{Level: 50, MR: 200}, skill); got != 44 {
		t.Errorf("創角智力的魔法命中每點多 2%%：%d", got)
	}
	for _, tt := range []struct {
		name               string
		attacker, defender int16
		intel, want        int
	}{
		{"攻方等級較高", 51, 50, 18, 60},
		{"攻防等級相同", 50, 50, 18, 40},
		{"攻方等級較低", 49, 50, 18, 20},
		{"目前的智力不影響", 51, 50, 45, 60},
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
