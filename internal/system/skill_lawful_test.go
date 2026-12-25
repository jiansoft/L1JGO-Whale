package system

import (
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/net/packet"
)

// 施展黑魔法扣正義值，會送給自己與旁人；一般魔法不變，最低到 -32767。
func TestDarkSpellsCostLawful(t *testing.T) {
	d := newDuel(t)
	fixStatusRoll(t, 0)
	cast := func(skillID, lawful int32) (packets [][]byte, after int32) {
		d.refresh(t)
		d.caster.Lawful = lawful
		packets = d.cast(d.caster, skillID, d.target.CharID)
		return packets, d.caster.Lawful
	}
	for _, tt := range []struct {
		name                string
		skillID, from, want int32
	}{
		{"光箭", 4, 100, 100},
		{"寒冷戰慄", 10, 100, 98},
		{"木乃伊的詛咒", 33, 100, -400},
		{"冰雪暴（範圍）", 59, 100, 90},
		{"究極光裂術", 77, 500, 501},
		{"究極光裂術（正義值不夠）", 77, 499, 499},
		{"到底了", 33, -32600, -32767},
	} {
		packets, got := cast(tt.skillID, tt.from)
		if got != tt.want {
			t.Errorf("%s：正義值 %d → %d，應為 %d", tt.name, tt.from, got, tt.want)
		}
		isLawful := func(b []byte) bool { return b[0] == packet.S_OPCODE_LAWFUL }
		if changed := tt.from != tt.want; slices.ContainsFunc(packets, isLawful) != changed ||
			slices.ContainsFunc(drainSkillTestPackets(d.target.Session), isLawful) != changed {
			t.Errorf("%s：正義值變動時才通知自己與旁人", tt.name)
		}
	}
}

// 造屍術走另一條消耗路徑，一樣要扣。
func TestZombieCostsLawful(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	corpse := d.npc(t, highWolf, duelX+1, duelY+1)
	corpse.Dead, corpse.DeleteTimer, corpse.Level = true, 100, 1
	d.cast(d.caster, 41, corpse.ID)
	if d.caster.Lawful != disintegrateLawful-10 {
		t.Errorf("正義值 %d，應少 10", d.caster.Lawful)
	}
}
