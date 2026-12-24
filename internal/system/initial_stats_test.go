package system

import (
	"testing"

	"github.com/l1jgo/server/internal/charcalc"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// 創角時分配的能力會讓攻擊、射擊、魔法、迴避、耗魔與回復永久變好。
func TestInitialStatsImproveCombat(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	q := w.player(t, 2, "乙")
	set := func(class int16, s charcalc.InitialStats) {
		p.ClassType = class
		p.SetInitial(s)
	}
	sheet := func() (out [9]int) {
		melee, _ := newPlayerStrike(p, w.deps.Items, false)
		shot := newPlayerShot(p, 1)
		ctx := w.skill.buildPlayerSkillDamageContext(p, q, &data.SkillInfo{SkillID: 4})
		return [...]int{melee.Hit, melee.DmgMod, shot.Hit, shot.DmgMod, playerER(p),
			ctx.AttackerMagicHit, ctx.AttackerFlatDmg, ctx.AttackerMagicCrit, adjustedSkillMPConsume(p, &data.SkillInfo{SkillID: 151, MpConsume: 10})}
	}
	for _, tt := range []struct {
		name  string
		class int16
		stats charcalc.InitialStats
		want  [9]int // 近戰命中、傷害、弓命中、傷害、迴避、魔法命中、傷害、爆擊、耗魔
	}{
		{"騎士", 1, charcalc.InitialStats{Str: 20, Dex: 16, Int: 11}, [9]int{4, 4, 0, 0, 3, 1, 0, 0, -2}},
		{"妖精", 2, charcalc.InitialStats{Str: 12, Dex: 18, Int: 14}, [9]int{0, 1, 3, 3, 0, 1, 0, 2, 0}},
		{"法師", classWizard, charcalc.InitialStats{Str: 8, Dex: 9, Int: 18}, [9]int{0, 0, 0, 0, 1, 1, 1, 8, 0}},
	} {
		set(tt.class, charcalc.InitialStats{})
		plain := sheet()
		set(tt.class, tt.stats)
		got := sheet()
		for i := range got {
			got[i] -= plain[i]
		}
		if got != tt.want {
			t.Errorf("%s 的加成 %v，應為 %v", tt.name, got, tt.want)
		}
	}
	// 有害的狀態魔法每點多 2%
	set(classWizard, charcalc.InitialStats{})
	low := playerStatusCaster(p).bonus
	set(classWizard, charcalc.InitialStats{Int: 14})
	if got := playerStatusCaster(p).bonus - low; got != 2 {
		t.Errorf("狀態魔法多 %d%%", got)
	}
}

// 裝備與輔助魔法加的體質、精神不影響升級得到的血量與魔力，創角體質會。
func TestLevelUpUsesBaseStats(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	p.ClassType = 1
	p.SetInitial(charcalc.InitialStats{Con: 17})
	gain := func() int32 {
		p.Level, p.MaxHP, p.Con = 10, 100, 15+30
		p.EquipBonuses = world.EquipStats{AddCon: 30}
		p.Exp = int32(w.deps.Scripting.ExpForLevel(11))
		if syncLevelWithExp(p, w.deps) != 1 {
			t.Fatal("應升一級")
		}
		return p.MaxHP - 100
	}
	for range 50 {
		if got := gain(); got < 17+3 || got > 18+3 {
			t.Fatalf("升級多 %d 點血，應為 20～21", got)
		}
	}
}
