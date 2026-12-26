package system

import (
	"bytes"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

const (
	weaponBaphometStaff int32 = 124
	weaponBalrogSword   int32 = 203 // 炎魔的雙手劍，波及 2 格
	weaponSilenceSword  int32 = 47
	weaponFlameAngelBow int32 = 205 // 熾炎天使弓
)

// strikeUntil 讓乙一直用武器打甲，直到特效發動，回傳那一下多出來的傷害。
func (f *petFight) strikeUntil(t *testing.T, what string, done func(extra int32) bool) (extra int32) {
	t.Helper()
	until(t, what, func() bool {
		extra = weaponProcOnPlayer(f.deps, f.rival, f.owner, []*world.PlayerInfo{f.owner, f.rival})
		f.drain()
		return done(extra)
	})
	return extra
}

// 武器的魔法打玩家也會發動，傷害看智力與魔攻，再依對方的魔防與屬性抗性減少。
func TestWeaponSpellsHurtPlayers(t *testing.T) {
	f := newPetFight(t)
	hurts := func(extra int32) bool { return extra > 0 }
	for _, weapon := range []int32{weaponBaphometStaff, 264, 263, 260, weaponBalrogSword, 54} {
		wield(t, f.deps, f.rival, weapon)
		f.strikeUntil(t, "武器特效傷害玩家", hurts)
	}

	wield(t, f.deps, f.rival, weaponBaphometStaff)
	f.owner.MR, f.owner.BaseMR = 0, 0
	power := float64(int(f.rival.Intel) + calcPlayerSPLikeJava(f.rival))
	between := func(what string, lowest, highest float64) {
		t.Helper()
		for range 20 {
			if got := float64(f.strikeUntil(t, what, hurts)); got < lowest-1 || got > highest+1 {
				t.Errorf("%s：傷害 %.0f，應在 %.0f 到 %.0f", what, got, lowest, highest)
			}
		}
	}
	between("巴風特魔杖", power*1.8, power*3.6)
	f.owner.EarthRes = 50 // 32×0.32＝16，剛好減半
	between("地屬性抗性 50", power*0.9, power*1.8)
	f.owner.EarthRes, f.owner.MR = 0, 100
	between("魔防 100", power*0.9, power*1.8)
	f.owner.MR = 0
	f.rival.AddBuff(&world.ActiveBuff{SkillID: skillBerserkers, TicksLeft: 1000})
	between("狂暴術", power*2, power*3.8)

	wield(t, f.deps, f.rival, 35)
	f.rival.Equip.Set(world.SlotWeapon, nil)
	for _, weapon := range []int32{0, 35} {
		if weapon != 0 {
			wield(t, f.deps, f.rival, weapon)
		}
		for range 300 {
			if weaponProcOnPlayer(f.deps, f.rival, f.owner, nil) != 0 {
				t.Fatalf("武器 %d 沒有特效", weapon)
			}
		}
	}
}

// 冰凍的人不受傷，魔法屏障抵銷一次；沉默之劍讓對方不能施法。
func TestWeaponSpellBlockedAndStatus(t *testing.T) {
	f := newPetFight(t)
	wield(t, f.deps, f.rival, weaponBaphometStaff)
	f.owner.AddBuff(&world.ActiveBuff{SkillID: npcIceLanceSkillID, TicksLeft: 1000})
	for range 300 {
		if weaponProcOnPlayer(f.deps, f.rival, f.owner, nil) != 0 {
			t.Fatal("冰凍的人不應受傷")
		}
	}
	f.owner.RemoveBuff(npcIceLanceSkillID)

	f.owner.AddBuff(&world.ActiveBuff{SkillID: skillCounterMagic, TicksLeft: 1000})
	if got := f.strikeUntil(t, "魔法屏障抵銷一次", func(extra int32) bool { return extra > 0 || !f.owner.HasBuff(skillCounterMagic) }); got != 0 {
		t.Errorf("被屏障抵銷的一下仍有 %d 傷害", got)
	}

	wield(t, f.deps, f.rival, weaponSilenceSword)
	f.strikeUntil(t, "沉默", func(int32) bool { return f.owner.Silenced })
	if buff := f.owner.GetBuff(64); buff == nil || buff.TicksLeft != 16*statusTicksPerSec {
		t.Errorf("沉默狀態：%+v", buff)
	}
}

// 打玩家時範圍傷害會波及旁邊的人、別人的寵物和怪物；打怪物時只波及怪物。
func TestWeaponSpellSplash(t *testing.T) {
	f := newPetFight(t)
	by, far, gone := f.player(t, 3, "丙"), f.player(t, 4, "丁"), f.player(t, 5, "戊")
	ws := f.deps.World
	ws.UpdatePosition(by.SessionID, f.owner.X-1, f.owner.Y, f.owner.MapID, 0)
	ws.UpdatePosition(far.SessionID, f.owner.X-4, f.owner.Y, f.owner.MapID, 0)
	ws.UpdatePosition(gone.SessionID, f.owner.X, f.owner.Y-1, f.owner.MapID, 0)
	for _, p := range []*world.PlayerInfo{by, far, gone} {
		p.HP, p.MaxHP, p.Lawful = 30000, 30000, 1000
	}
	gone.Dead, by.Sleeped = true, true
	near := f.npc(t, 45005, f.owner.X, f.owner.Y+1)
	near.HP, near.MaxHP = 1000000, 1000000
	wield(t, f.deps, f.rival, weaponBalrogSword)
	f.rival.AttackView = true
	ownerHP := f.owner.HP

	f.strikeUntil(t, "波及旁邊的人", func(int32) bool { return by.HP < by.MaxHP })
	if by.Sleeped || !f.rival.PinkName {
		t.Errorf("被波及的人應醒來 %v，動手的人應變粉名 %v", by.Sleeped, f.rival.PinkName)
	}
	if f.pet.HP == f.pet.MaxHP || near.HP == near.MaxHP {
		t.Errorf("對方的寵物 %d/%d 與怪物 %d/%d 應受傷", f.pet.HP, f.pet.MaxHP, near.HP, near.MaxHP)
	}
	if f.rivalPet.HP != f.rivalPet.MaxHP || far.HP != far.MaxHP || gone.HP != gone.MaxHP || f.owner.HP != ownerHP {
		t.Errorf("自己的寵物 %d、遠處的 %d、倒下的 %d 不應受傷，打中的人 %d 由普攻結算", f.rivalPet.HP, far.HP, gone.HP, f.owner.HP)
	}

	// 波及致死算 PK
	f.rival.PinkName, f.rival.PinkNameTicks = false, 0
	f.strikeUntil(t, "波及致死", func(int32) bool { by.HP = min(by.HP, 1); return by.Dead })
	if f.rival.PKCount != 1 || !f.rival.Wanted() {
		t.Errorf("波及打死無辜的人：PK=%d 通緝=%v", f.rival.PKCount, f.rival.Wanted())
	}

	// 打寵物和打玩家一樣，打怪物時人不會被波及
	nearby := []*world.PlayerInfo{f.owner, f.rival}
	hp := f.owner.HP
	body := findCompanion(ws, f.pet.ID).fullBody(f.deps.Npcs)
	until(t, "打寵物波及主人", func() bool {
		processWeaponSkillProc(f.rival, body, weaponBalrogSword, nearby, f.deps)
		f.drain()
		return f.owner.HP < hp
	})
	hp = f.owner.HP
	for range 300 {
		processWeaponSkillProc(f.rival, near, weaponBalrogSword, nearby, f.deps)
		f.drain()
	}
	if f.owner.HP != hp {
		t.Error("打怪物時不應波及玩家")
	}

	// 安全區裡不波及
	f.toTown(t)
	ws.UpdatePosition(far.SessionID, sweepX, sweepY+1, sweepMap, 0)
	ws.UpdatePosition(f.owner.SessionID, sweepX, sweepY, sweepMap, 0)
	petHP := f.pet.HP
	for range 300 {
		weaponProcOnPlayer(f.deps, f.rival, f.owner, nearby)
		f.drain()
	}
	if far.HP != far.MaxHP || f.pet.HP != petHP {
		t.Errorf("安全區裡的人 %d 與寵物 %d 不應受傷", far.HP, f.pet.HP)
	}
}

// 近戰與弓箭打玩家時都看得到特效，傷害也加上去了。
func TestAttacksOnPlayerCastWeaponSpell(t *testing.T) {
	d := newDuel(t)
	for _, tt := range []struct {
		name        string
		weapon, gfx int32
		attack      func(attacker, target *world.PlayerInfo)
	}{
		{"近戰", weaponBaphometStaff, 129, d.deps.PvP.HandlePvPAttack},
		{"弓箭", weaponFlameAngelBow, 6288, d.deps.PvP.HandlePvPFarAttack},
	} {
		until(t, tt.name+"發動武器特效", func() bool {
			d.arm(t, d.caster)
			wield(t, d.deps, d.caster, tt.weapon)
			give(t, d.deps, d.caster, testArrow, 10)
			resetPlayer(d.target, 1)
			d.target.HP, d.target.MaxHP = 5000, 5000
			d.drain()
			tt.attack(d.caster, d.target)
			packets := drainSkillTestPackets(d.target.Session)
			seen := hasExactPacket(packets, handler.BuildSkillEffect(d.target.CharID, tt.gfx))
			for _, pkt := range packets { // 飛過去的特效
				seen = seen || tt.name == "弓箭" && bytes.Contains(pkt, []byte{byte(tt.gfx & 0xff), byte(tt.gfx >> 8), 6})
			}
			return seen && d.target.HP < 5000
		})
	}
}
