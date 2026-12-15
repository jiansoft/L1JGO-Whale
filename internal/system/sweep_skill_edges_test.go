package system

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 每個技能在邊界情境下施放：目標在別處或太遠、目標帶防護效果、施法者與目標實力懸殊、
// 技能沒有設定持續時間。確認不會 panic、HP/MP 保持合理。
func TestSweepCastEverySkillEdgeTargets(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	other := w.player(t, 2, "乙")
	w.inField(t, p)

	skills := w.deps.Skills.All()
	slices.SortFunc(skills, func(a, b *data.SkillInfo) int { return int(a.SkillID - b.SkillID) })
	known := make([]int32, 0, len(skills))
	for _, s := range skills {
		known = append(known, s.SkillID)
	}
	mobs := []*world.NpcInfo{
		w.npc(t, 45005, p.X+1, p.Y), w.npc(t, 45065, p.X+2, p.Y), w.npc(t, 45546, p.X, p.Y+2), w.npc(t, 70009, p.X-1, p.Y),
	}

	reset := func(strong bool, class int16) {
		for i, pl := range []*world.PlayerInfo{p, other} {
			resetPlayer(pl, class)
			pl.KnownSpells = known
			pl.HP, pl.MP, pl.MaxHP, pl.MaxMP = 5000, 5000, 5000, 5000
			pl.Lawful, pl.ElfAttr = int32(i)*20000-10000, class%5
			for _, id := range []int32{40318, 40319, 40320, 40321, 49158, 49157, 40006, 41246, 40308} {
				if w.deps.Items.Get(id) != nil {
					give(t, w.deps, pl, id, 1000)
				}
			}
			sword := give(t, w.deps, pl, 58, 1)
			w.deps.Equip.EquipWeapon(pl.Session, pl, sword, w.deps.Items.Get(58))
		}
		if strong {
			p.Level, p.Intel, p.SP, other.Level, other.MR = 99, 60, 40, 5, 0
		} else {
			p.Level, p.Intel, p.SP, other.Level, other.MR = 5, 8, 0, 99, 250
		}
		for i, n := range mobs {
			w.deps.World.UpdateNpcPosition(n.ID, p.X+1+int32(i%2), p.Y+int32(i/2), n.Heading)
			n.Dead, n.HP, n.MP, n.MapID, n.ShowID = false, n.MaxHP, n.MaxMP, p.MapID, 0
			n.Paralyzed, n.Sleeped, n.AggroTarget, n.ActiveDebuffs = false, false, 0, nil
			n.HiddenStatus = 0
		}
	}
	guard := func(ids ...int32) {
		for _, id := range ids {
			other.AddBuff(activeBuff(id, 500))
		}
	}

	type scene struct {
		name  string
		setup func(i int) int32
	}
	mob := func(i int) *world.NpcInfo { return mobs[i%len(mobs)] }
	scenes := []scene{
		{"別張地圖的怪", func(i int) int32 { n := mob(i); n.MapID = 0; return n.ID }},
		{"別個副本的怪", func(i int) int32 { n := mob(i); n.ShowID = 5; return n.ID }},
		{"太遠的怪", func(i int) int32 { n := mob(i); w.deps.World.UpdateNpcPosition(n.ID, p.X+40, p.Y, 0); return n.ID }},
		{"隱形的怪", func(i int) int32 { n := mob(i); n.HiddenStatus = 1; return n.ID }},
		{"各種怪", func(i int) int32 { return mob(i).ID }},
		{"絕對屏障", func(int) int32 { guard(78); other.AbsoluteBarrier = true; return other.CharID }},
		{"魔法屏障", func(int) int32 { guard(31, 134); return other.CharID }},
		{"聖結界與反射", func(int) int32 { guard(68, 91, 156, 157); return other.CharID }},
		{"已加速與緩速", func(int) int32 {
			other.MoveSpeed, other.HasteTicks, other.BraveSpeed = 1, 100, 1
			guard(43, 54, 29, 76, 152, 87, 33, 50, 66, 103, 1000, 1001)
			return other.CharID
		}},
		{"無防護玩家", func(int) int32 { return other.CharID }},
		{"隊友", func(int) int32 {
			if w.deps.World.Parties.GetParty(p.CharID) == nil {
				w.deps.World.Parties.CreateParty(p.CharID, other.CharID, world.PartyTypeNormal)
			}
			p.ClanID, other.ClanID, other.HP, other.MP = 7, 7, 10, 10
			return other.CharID
		}},
	}

	var ps panics
	cast := func(skill *data.SkillInfo, label string, target int32) {
		req := handler.SkillRequest{
			SessionID: p.SessionID, SkillID: skill.SkillID, TargetID: target,
			TargetX: p.X + 1, TargetY: p.Y, MapID: int32(p.MapID), BookmarkID: 9, SummonID: 1, TargetName: "不存在",
		}
		if skill.ItemConsumeID != 0 && w.deps.Items.Get(int32(skill.ItemConsumeID)) != nil {
			give(t, w.deps, p, int32(skill.ItemConsumeID), 1000)
		}
		ps.run(label, func() {
			w.skill.QueueSkill(req)
			w.skill.Update(200 * time.Millisecond)
			w.combat.Update(200 * time.Millisecond)
			for _, pl := range []*world.PlayerInfo{p, other} {
				for _, b := range pl.ActiveBuffs {
					b.TicksLeft = 1
				}
				w.deps.Skill.TickPlayerBuffs(pl)
			}
		})
		checkVitals(t, label, p)
		checkVitals(t, label, other)
		w.drain()
	}
	for i, skill := range skills {
		for j, sc := range scenes {
			reset((i+j)%2 == 0, int16((i+j)%7))
			cast(skill, fmt.Sprintf("技能 %d %s %s", skill.SkillID, skill.Name, sc.name), sc.setup(i+j))
		}
		// 沒有持續時間時使用各技能自己的預設值
		old := skill.BuffDuration
		skill.BuffDuration = 0
		for j := range 24 {
			reset(j%6 != 5, int16(j%7))
			target := mob(j).ID
			if j%2 == 1 {
				target = other.CharID
			}
			cast(skill, fmt.Sprintf("技能 %d %s 無持續時間", skill.SkillID, skill.Name), target)
		}
		skill.BuffDuration = old
		if t.Failed() {
			break
		}
	}
	ps.report(t)
}

// 每個技能直接走怪物減益分支：有無持續時間、施法者強弱都要能完成；
// 強者對弱怪多次施放後，至少會有減益生效，弱者對強怪不可讓怪物扣血成負值。
func TestNpcDebuffSkillsAcrossCasterStrength(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	mob := w.npc(t, 45005, p.X+1, p.Y)
	applied := 0
	for _, skill := range w.deps.Skills.All() {
		old := skill.BuffDuration
		for i := range 40 {
			resetPlayer(p, int16(i%7))
			p.HP, p.MaxHP, p.MP, p.MaxMP, p.ElfAttr = 5000, 5000, 5000, 5000, int16(i%5)
			if i%2 == 0 {
				p.Level, p.Intel, mob.Level, mob.MR = 99, 60, 1, 0
			} else {
				p.Level, p.Intel, mob.Level, mob.MR = 1+int16(i%3)*20, 8, 20, 200
			}
			skill.BuffDuration = 0
			if i >= 20 {
				skill.BuffDuration = old
			}
			mob.HP, mob.Dead, mob.ActiveDebuffs, mob.Impl = mob.MaxHP, false, nil, "L1Monster"
			if i == 39 {
				mob.Impl = "L1Merchant"
			}
			w.skill.executeNpcDebuffSkill(p.Session, p, skill, mob)
			applied += len(mob.ActiveDebuffs)
			if mob.HP < 0 {
				t.Fatalf("技能 %d：怪物 HP=%d", skill.SkillID, mob.HP)
			}
			w.drain()
		}
		skill.BuffDuration = old
	}
	if applied == 0 {
		t.Error("沒有任何減益生效")
	}
}

// 每個技能直接走各種施放分支（對玩家、隊友、怪物、自己、地面與卷軸），
// 施法者強弱交錯、含沒有持續時間的情況。
func TestEverySkillExecutorAcrossTargets(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	other := w.player(t, 2, "乙")
	w.inField(t, p)
	mob := w.npc(t, 45005, p.X+1, p.Y)
	sys := w.skill
	var ps panics
	for _, skill := range w.deps.Skills.All() {
		old := skill.BuffDuration
		for i := range 12 {
			for j, pl := range []*world.PlayerInfo{p, other} {
				resetPlayer(pl, int16((i+j)%7))
				pl.HP, pl.MP, pl.MaxHP, pl.MaxMP, pl.ElfAttr = 5000, 5000, 5000, 5000, int16(1+i%4)
				pl.ClanID = 7
				give(t, w.deps, pl, world.AdenaItemID, 100000)
				sword := give(t, w.deps, pl, 58, 1)
				w.deps.Equip.EquipWeapon(pl.Session, pl, sword, w.deps.Items.Get(58))
			}
			w.deps.World.UpdatePosition(other.SessionID, p.X+1, p.Y+1, p.MapID, 0)
			if i%2 == 0 {
				p.Level, p.Intel, p.SP, other.Level, other.MR, mob.Level, mob.MR = 99, 60, 40, 5, 0, 1, 0
			} else {
				p.Level, p.Intel, p.SP, other.Level, other.MR, mob.Level, mob.MR = 5, 8, 0, 99, 250, 80, 200
			}
			switch i % 4 {
			case 1:
				other.PoisonType, other.CurseType, other.Invisible = 1, 1, true
			case 2:
				other.MoveSpeed, other.HasteTicks, other.BraveSpeed = 2, 100, 4
			case 3:
				other.AbsoluteBarrier, other.Paralyzed, other.Sleeped = true, true, true
			}
			skill.BuffDuration = 0
			if i >= 4 {
				skill.BuffDuration = old
			}
			mob.HP, mob.Dead, mob.ActiveDebuffs, mob.Paralyzed, mob.Sleeped = mob.MaxHP, false, nil, false, false
			label := fmt.Sprintf("技能 %d %s 第 %d 組", skill.SkillID, skill.Name, i)
			ps.run(label, func() {
				sys.executeBuffSkill(p.Session, p, skill, other.CharID, "測試")
				sys.executeBuffSkill(p.Session, p, skill, p.CharID)
				sys.executeAttackSkill(p.Session, p, skill, mob.ID)
				sys.executeAttackSkillOnPlayer(p.Session, p, skill, other)
				sys.executeSelfSkill(p.Session, p, skill)
				sys.executeGroundTargetSkill(p.Session, p, skill, p.X+2, p.Y)
				sys.castMagicScrollSkill(p.Session, p, skill, other.CharID, other.X, other.Y, time.Now())
				sys.applyBuffEffect(other, skill)
				sys.cancelAllBuffs(other)
				for _, b := range p.ActiveBuffs {
					b.TicksLeft = 1
				}
				sys.tickPlayerBuffs(p)
			})
			checkVitals(t, label, p)
			checkVitals(t, label, other)
			w.drain()
		}
		skill.BuffDuration = old
		if t.Failed() {
			break
		}
	}
	ps.report(t)
}
