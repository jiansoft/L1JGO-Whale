package system

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 智力越高，法師魔法與騎士技能用掉的魔力越少；魔法頭盔再讓特定魔法減半。
func TestSkillMPCost(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for _, tt := range []struct {
		name  string
		intel int16
		helm  int32
		skill int32
		mp    int
		want  int
	}{
		{"智力 12 沒有減免", 12, 0, 74, 60, 60},
		{"一級魔法不減免", 25, 0, 4, 10, 10},
		{"智力 13 的二級魔法", 13, 0, 9, 10, 9},
		{"智力 25 的二級魔法也只少 1", 25, 0, 9, 10, 9},
		{"八級以上的魔法智力 19 少 7", 19, 0, 74, 60, 53},
		{"同樣的魔法智力 15 少 3", 15, 0, 74, 60, 57},
		{"最低消耗 1 點", 25, 0, 57, 3, 1},
		{"精靈魔法不看智力", 25, 0, 151, 10, 10},
		{"騎士智力 17 少 5", 17, 0, 87, 15, 10},
		{"騎士智力 18 少 6", 18, 0, 87, 15, 9},
		{"騎士智力 23 少 8", 23, 0, 87, 15, 7},
		{"敏捷魔法頭盔的加速術", 12, 20013, 43, 40, 20},
		{"治癒魔法頭盔的中級治癒術", 12, 20014, 19, 20, 10},
		{"力量魔法頭盔的體魄強健術", 12, 20015, 42, 50, 25},
		{"力量魔法頭盔不管加速術", 12, 20015, 43, 40, 40},
		{"風之頭盔的加速術固定 25", 12, 20023, 43, 40, 25},
		{"風之頭盔的強力加速術", 12, 20023, 54, 60, 30},
		{"先扣智力再減半", 13, 20014, 19, 20, 9},
		{"不用魔力的技能", 25, 0, 74, 0, 0},
	} {
		p.Inv, p.Intel = world.NewInventory(), tt.intel
		if tt.helm != 0 {
			give(t, w.deps, p, tt.helm, 1).Equipped = true
		}
		if got := adjustedSkillMPConsume(p, &data.SkillInfo{SkillID: tt.skill, MpConsume: tt.mp}); got != tt.want {
			t.Errorf("%s：%d，應為 %d", tt.name, got, tt.want)
		}
	}
	if got := adjustedSkillMPConsume(nil, &data.SkillInfo{SkillID: 74, MpConsume: 60}); got != 60 {
		t.Errorf("沒有施法者時照原本的消耗：%d", got)
	}
}

// 魔法消除讓抗魔剩四分之一，挨到下一個攻擊魔法（玩家或怪物的）就解除。
func TestEraseMagicQuartersResistance(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	target := d.target
	target.MR, target.BaseMR = 90, 10
	const energyBolt = 4
	skill := d.deps.Skills.Get(energyBolt)
	mob := d.npc(t, 45008, duelX, duelY+1)
	for name, hit := range map[string]func(){
		"玩家的魔法": func() { d.skill.executeAttackSkillOnPlayer(d.caster.Session, d.caster, skill, target) },
		"怪物的範圍魔法": func() {
			area := *skill
			area.Area = 3
			d.npcAI.npcAreaMagic(mob, &area, 10, target.X, target.Y, []*world.PlayerInfo{target})
		},
	} {
		target.HP, target.MaxHP = 30000, 30000
		target.AddBuff(activeBuff(skillEraseMagic, 100))
		if got := handler.TotalMR(target); got != 25 {
			t.Fatalf("%s：魔法消除中的抗魔 %d，應為 25", name, got)
		}
		hit()
		if target.HasBuff(skillEraseMagic) || handler.TotalMR(target) != 100 {
			t.Errorf("%s：打中後應解除，抗魔 %d", name, handler.TotalMR(target))
		}
		d.drain()
	}
}

// 怪物的範圍魔法也要扣掉玩家的減傷。
func TestMonsterAreaMagicRespectsReduction(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	mob := d.npc(t, 45008, duelX, duelY+1)
	skill := &data.SkillInfo{SkillID: 4, DamageValue: 200, Area: 3}
	lost := func() int32 {
		d.target.HP, d.target.MaxHP, d.target.MR, d.target.BaseMR = 30000, 30000, 0, 0
		d.target.MagicHitAt = time.Time{}
		d.npcAI.npcAreaMagic(mob, skill, 10, d.target.X, d.target.Y, []*world.PlayerInfo{d.target})
		d.drain()
		return 30000 - d.target.HP
	}
	plain := lost()
	d.target.AddBuff(activeBuff(68, 100))
	d.target.EquipBonuses.DmgReduction = 10
	if got := lost(); plain == 0 || got != (plain-10)/2 {
		t.Errorf("沒有減傷 %d，先扣 10 再減半應為 %d，得到 %d", plain, (plain-10)/2, got)
	}
}

// 會心一擊的傷害是全部的魔力，會被抗魔減少。
func TestFinalBurnRespectsResistance(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	skill := d.deps.Skills.Get(skillFinalBurn)
	for mr, want := range map[int16]int32{0: 1000, 100: 500} {
		d.caster.MP, d.caster.Intel, d.caster.InitBonus.MagicHit = 1000, 12, 0
		d.target.HP, d.target.MaxHP, d.target.MR, d.target.BaseMR = 30000, 30000, mr, 0
		d.target.MagicHitAt = time.Time{}
		d.skill.executeAttackSkillOnPlayer(d.caster.Session, d.caster, skill, d.target)
		if got := 30000 - d.target.HP; got != want {
			t.Errorf("抗魔 %d：%d，應為 %d", mr, got, want)
		}
		d.drain()
	}
}

// 骷髏毀壞是用武器打一下再多 10 點，沒打中就沒有暈眩；特效編號不能超過客戶端的上限。
func TestBoneBreakIsWeaponStrike(t *testing.T) {
	fixStatusRoll(t, 0)
	d := newDuel(t)
	skill := d.deps.Skills.Get(skillBoneBreak)
	mob := d.npc(t, 45008, duelX, duelY+1)
	const maxClientGfx = 12339
	for _, tt := range []struct {
		name string
		hit  int16
		item int32
		low  int32
		high int32
	}{
		{"雙手劍", 500, testTwoHandSword, 11, 80},
		{"奇古獸固定 10 點", 0, testKiringku, 10, 10},
		{"很難打中", -500, testTwoHandSword, 11, 80},
	} {
		resetPlayer(d.caster, 6)
		wield(t, d.deps, d.caster, tt.item)
		d.caster.Level, d.caster.HitMod, d.caster.DmgMod = 1, tt.hit, 0
		stunned, missed := false, false
		for range 40 {
			resetPlayer(d.target, 1)
			d.target.HP, d.target.MaxHP, d.target.Paralyzed, d.target.AC = 30000, 30000, false, -10
			mob.HP, mob.MaxHP, mob.Paralyzed, mob.ActiveDebuffs, mob.AC = 30000, 30000, false, nil, -10
			d.drain()
			d.skill.executeAttackSkillOnPlayer(d.caster.Session, d.caster, skill, d.target)
			d.skill.executeAttackSkill(d.caster.Session, d.caster, skill, mob.ID)
			for _, pkt := range drainSkillTestPackets(d.caster.Session) {
				if pkt[0] == packet.S_OPCODE_EFFECT && binary.LittleEndian.Uint16(pkt[5:]) > maxClientGfx {
					t.Fatalf("特效 %d 會讓客戶端閃退", binary.LittleEndian.Uint16(pkt[5:]))
				}
			}
			for _, lost := range []int32{30000 - d.target.HP, 30000 - mob.HP} {
				if lost != 0 && (lost < tt.low || lost > tt.high) {
					t.Fatalf("%s：傷害 %d，應為 %d～%d", tt.name, lost, tt.low, tt.high)
				}
			}
			if d.target.Paralyzed && d.target.HP == 30000 || mob.Paralyzed && mob.HP == 30000 {
				t.Fatalf("%s：沒打中不應暈眩", tt.name)
			}
			stunned = stunned || d.target.Paralyzed && mob.Paralyzed
			missed = missed || d.target.HP == 30000 && mob.HP == 30000
		}
		if hard := tt.hit < 0; !stunned && !hard || hard && !missed {
			t.Errorf("%s：暈眩=%v 落空=%v", tt.name, stunned, missed)
		}
	}
}

// 沉睡之霧與集體緩速術對玩家施放時，周圍 3 格的人、怪物與別人的寵物都會中。
func TestAreaStatusSpreadsFromPlayer(t *testing.T) {
	for _, skillID := range []int32{skillFogOfSleep, 76} {
		fixStatusRoll(t, 0)
		d := newDuel(t)
		d.refresh(t)
		near, far := d.player(t, 3, "丙"), d.player(t, 4, "丁")
		d.place(near, duelX+3, duelY)
		d.place(far, duelX+6, duelY)
		mob := d.npc(t, 45008, duelX+2, duelY+1)
		pet := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: d.target.CharID, NpcID: highWolf, Level: 1, HP: 100, MaxHP: 100, X: duelX + 2, Y: duelY, MapID: sweepMap}
		d.deps.World.AddPet(pet)
		for _, p := range []*world.PlayerInfo{d.target, near, far} {
			p.MR, p.BaseMR, p.MoveSpeed, p.HP, p.MaxHP = 0, 0, 0, 1000, 1000
		}
		d.skill.executeBuffSkill(d.caster.Session, d.caster, d.deps.Skills.Get(skillID), d.target.CharID)
		for name, got := range map[string]bool{
			"目標": d.target.HasBuff(skillID), "3 格內的人": near.HasBuff(skillID),
			"怪物": mob.HasDebuff(skillID) || mob.Sleeped, "別人的寵物": pet.Statuses[skillID] > 0 || skillID == 76, // 集體緩速術對寵物一定失敗
		} {
			if !got {
				t.Errorf("技能 %d 沒有影響到%s", skillID, name)
			}
		}
		if far.HasBuff(skillID) || d.caster.HasBuff(skillID) {
			t.Errorf("技能 %d 不應影響 5 格外的人或施法者", skillID)
		}

		// 沒中的人只收到暈眩感的訊息，受魔法屏障保護的人不受影響
		fixStatusRoll(t, 99)
		near.RemoveBuff(skillID)
		d.skill.afflictBystander(d.caster, near, d.deps.Skills.Get(skillID), nil)
		if near.HasBuff(skillID) {
			t.Errorf("技能 %d 沒擲中不應生效", skillID)
		}
		fixStatusRoll(t, 0)
		near.AddBuff(activeBuff(31, 100))
		d.skill.afflictBystander(d.caster, near, d.deps.Skills.Get(skillID), nil)
		if near.HasBuff(skillID) {
			t.Errorf("技能 %d 應被魔法屏障擋下", skillID)
		}
	}
}

func TestTamingCharismaCap(t *testing.T) {
	for _, tt := range []struct{ class, cha, want int16 }{
		{2, 18, 30}, {2, 30, 42}, {2, 60, 42}, {classWizard, 18, 24}, {classWizard, 36, 42}, {classWizard, 60, 42}, {0, 60, 60},
	} {
		if got := tamingCharisma(&world.PlayerInfo{ClassType: tt.class, Cha: tt.cha}); got != int(tt.want) {
			t.Errorf("職業 %d 魅力 %d：%d，應為 %d", tt.class, tt.cha, got, tt.want)
		}
	}
}

// 迷魅的怪物與殭屍跟隨一小時後，在原地恢復成野生怪物；召喚獸則是消失。
func TestTamedMonsterReturnsToWildAfterAnHour(t *testing.T) {
	d := newDuel(t)
	ws := d.deps.World
	d.deps.Summon = NewSummonSystem(d.deps)
	for _, tamed := range []bool{true, false} {
		sum := &world.SummonInfo{ID: world.NextNpcID(), OwnerCharID: d.caster.CharID, NpcID: 45008, HP: 30, MaxHP: 50,
			Status: world.SummonRest, Tamed: tamed, TimerTicks: 2, X: duelX + 1, Y: duelY + 1, MapID: sweepMap}
		ws.AddSummon(sum)
		wild := func() (n int) {
			for _, npc := range ws.GetNearbyNpcs(sum.X, sum.Y, sum.MapID) {
				if npc.NpcID == 45008 && npc.HP == 30 && !npc.Dead {
					n++
				}
			}
			return n
		}
		before := wild()
		d.compAI.tickSummons()
		if ws.GetSummon(sum.ID) == nil {
			t.Fatal("時間還沒到")
		}
		d.compAI.tickSummons()
		if ws.GetSummon(sum.ID) != nil {
			t.Error("時間到了還在跟隨")
		}
		if got := wild() - before; (got == 1) != tamed {
			t.Errorf("馴服=%v：變回 %d 隻野生怪物", tamed, got)
		}
	}
}
