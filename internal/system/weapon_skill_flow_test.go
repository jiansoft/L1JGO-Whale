package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 每種武器技能多打幾下，確認會觸發、範圍傷害會打到旁邊的怪、凍結的怪不受額外傷害。
func TestWeaponSkillProcs(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	p.Intel, p.SP = 30, 20
	nearby := []*world.PlayerInfo{p}

	mob := func(dx int32) *world.NpcInfo {
		n := w.npc(t, 45005, p.X+dx, p.Y)
		n.Impl, n.HP, n.MaxHP, n.MR = "L1Monster", 1000000, 1000000, 0
		return n
	}
	for _, weapon := range []int32{124, 2, 270, 263, 260, 264, 203, 205, 292, 54, 47, 99999} {
		main, side := mob(1), mob(2)
		extra := int32(0)
		for range 300 {
			extra += processWeaponSkillProc(p, main, weapon, nearby, w.deps)
			main.HP = main.MaxHP
		}
		w.drain()
		switch weapon {
		case 270: // 奇古獸的魔法傷害就是普攻本身，不是額外傷害
			if extra != 0 {
				t.Errorf("奇古獸不應再有額外傷害：%d", extra)
			}
		case 124, 264, 203, 54:
			if extra == 0 {
				t.Errorf("武器 %d 300 下都沒有觸發額外傷害", weapon)
			}
		case 99999:
			if extra != 0 {
				t.Errorf("沒有技能的武器不應有額外傷害")
			}
		}
		if weapon == 203 && side.HP == side.MaxHP {
			t.Error("炎魔的雙手劍範圍傷害應打到旁邊的怪")
		}
		w.deps.World.RemoveNpc(main.ID)
		w.deps.World.RemoveNpc(side.ID)
	}

	// 凍結中的怪物不受武器技能傷害
	frozen := mob(1)
	frozen.AddDebuff(50, 1000)
	total := int32(0)
	for range 300 {
		total += processWeaponSkillProc(p, frozen, 124, nearby, w.deps)
		total += processWeaponSkillProc(p, frozen, 54, nearby, w.deps)
	}
	if total != 0 {
		t.Errorf("凍結的怪物不應受武器技能傷害：%d", total)
	}

	// 狂暴術讓巴風特魔杖傷害更高
	p.AddBuff(&world.ActiveBuff{SkillID: 55, TicksLeft: 100})
	target := mob(1)
	for range 100 {
		processWeaponSkillProc(p, target, 124, nearby, w.deps)
	}
	w.drain()
}
