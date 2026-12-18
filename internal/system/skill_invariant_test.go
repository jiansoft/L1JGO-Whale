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

// combatStats 是 buff 會改動、到期後必須還原的屬性。
type combatStats struct {
	str, dex, con, wis, intel, cha                     int16
	ac, mr, sp, hit, dmg, bowHit, bowDmg               int16
	maxHP, maxMP                                       int32
	fire, water, wind, earth, dodge                    int16
	sustain, freeze, stun, stone, blind, sleep, critic int16
	hpr, mpr                                           int16
	weight                                             int
	paralyzed, sleeped, silenced, invisible, barrier   bool
}

func statsOf(p *world.PlayerInfo) combatStats {
	return combatStats{
		int16(p.Str), int16(p.Dex), int16(p.Con), int16(p.Wis), int16(p.Intel), int16(p.Cha),
		int16(p.AC), int16(p.MR), int16(p.SP), int16(p.HitMod), int16(p.DmgMod), int16(p.BowHitMod), int16(p.BowDmgMod),
		p.MaxHP, p.MaxMP,
		int16(p.FireRes), int16(p.WaterRes), int16(p.WindRes), int16(p.EarthRes), int16(p.Dodge),
		int16(p.RegistSustain), int16(p.RegistFreeze), int16(p.RegistStun), int16(p.RegistStone),
		int16(p.RegistBlind), int16(p.RegistSleep), int16(p.MagicCritical),
		int16(p.HPR), int16(p.MPR), int(p.WeightBonusPct),
		p.Paralyzed, p.Sleeped, p.Silenced, p.Invisible, p.AbsoluteBarrier,
	}
}

// sortedSkills 回傳依編號排序的全部技能。
func sortedSkills(w *fullWorld) []*data.SkillInfo {
	skills := w.deps.Skills.All()
	slices.SortFunc(skills, func(a, b *data.SkillInfo) int { return int(a.SkillID - b.SkillID) })
	return skills
}

// readyCaster 讓角色具備施放任何技能的條件。
func readyCaster(t *testing.T, w *fullWorld, p *world.PlayerInfo, class int16, known []int32) {
	t.Helper()
	resetPlayer(p, class)
	p.KnownSpells = known
	p.HP, p.MP, p.MaxHP, p.MaxMP = 5000, 5000, 5000, 5000
	p.Level, p.Intel, p.SP, p.HitMod = 90, 45, 40, 40
	p.Lawful = 32767
	give(t, w.deps, p, world.AdenaItemID, 1_000_000)
	for _, id := range []int32{40318, 40319, 40320, 40321, 49158, 49157, 40006, 41246} {
		if w.deps.Items.Get(id) != nil {
			give(t, w.deps, p, id, 1000)
		}
	}
}

// expireBuffs 讓所有 buff 走正常到期流程。
func expireBuffs(w *fullWorld, p *world.PlayerInfo) {
	for range 6 {
		if len(p.ActiveBuffs) == 0 {
			return
		}
		for _, b := range p.ActiveBuffs {
			b.TicksLeft = 1
		}
		if awakeSkillID(p) != 0 {
			p.MP = 0 // 覺醒沒有時限，MP 不足才解除
		}
		w.deps.Skill.TickPlayerBuffs(p)
	}
}

// TestBuffsRevertAfterExpiry 讓每個技能單放、重放，以及兩兩疊加後到期，
// 能力值與行動狀態必須回到施放前。
func TestBuffsRevertAfterExpiry(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	other := w.player(t, 2, "乙")

	skills := sortedSkills(w)
	known := make([]int32, 0, len(skills))
	for _, s := range skills {
		known = append(known, s.SkillID)
	}

	var ps panics
	cast := func(skill *data.SkillInfo, target *world.PlayerInfo) {
		p.SkillDelayUntil, p.MP, p.HP, p.Dead = time.Time{}, p.MaxMP, p.MaxHP, false
		if id := int32(skill.ItemConsumeID); id != 0 && w.deps.Items.Get(id) != nil {
			give(t, w.deps, p, id, 1000)
		}
		ps.run(fmt.Sprintf("技能 %d %s", skill.SkillID, skill.Name), func() {
			w.skill.QueueSkill(handler.SkillRequest{
				SessionID: p.SessionID, SkillID: skill.SkillID, TargetID: target.CharID,
				TargetX: target.X, TargetY: target.Y, MapID: int32(sweepMap), TargetName: target.Name,
			})
			w.skill.Update(200 * time.Millisecond)
		})
		w.drain()
	}

	// 只有會留下 buff 的技能需要做兩兩組合
	var buffs []*data.SkillInfo
	leaks := map[string]bool{}
	check := func(label string, target *world.PlayerInfo, before combatStats) {
		t.Helper()
		ps.run(label, func() { expireBuffs(w, target) })
		// 對自己施放傷害技能可能致死降級，能力值本來就會變
		if target.Dead || target.Level != 90 {
			return
		}
		if after := statsOf(target); after != before && len(leaks) < 25 {
			leaks[label] = true
			t.Errorf("%s：到期後未還原\n前 %+v\n後 %+v", label, before, after)
		}
		w.drain()
	}
	reset := func(class int16) {
		readyCaster(t, w, p, class, known)
		readyCaster(t, w, other, class, known)
		p.ClanID, other.ClanID, p.PartyID, other.PartyID = 7, 7, 0, 0
	}

	for i, skill := range skills {
		left := false
		for _, onSelf := range []bool{true, false} {
			for _, times := range []int{1, 2} {
				reset(int16(i % 7))
				target := p
				if !onSelf {
					target = other
				}
				before := statsOf(target)
				for range times {
					cast(skill, target)
				}
				left = left || len(target.ActiveBuffs) > 0
				check(fmt.Sprintf("技能 %d %s 施放 %d 次（對自己=%v）", skill.SkillID, skill.Name, times, onSelf), target, before)
			}
		}
		if left {
			buffs = append(buffs, skill)
		}
	}
	if len(buffs) == 0 {
		t.Fatal("沒有任何技能留下 buff")
	}
	t.Logf("%d 個技能會留下 buff", len(buffs))

	for _, a := range buffs {
		for j, b := range buffs {
			reset(int16(j % 7))
			before := statsOf(other)
			cast(a, other)
			cast(b, other)
			check(fmt.Sprintf("技能 %d %s 再疊 %d %s", a.SkillID, a.Name, b.SkillID, b.Name), other, before)
		}
		if len(leaks) >= 25 {
			break
		}
	}
	ps.report(t)
}

// TestNpcDebuffsWearOff 反覆對怪物施放每個技能，狀態全部到期後怪物必須能行動。
func TestNpcDebuffsWearOff(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")

	skills := sortedSkills(w)
	known := make([]int32, 0, len(skills))
	for _, s := range skills {
		known = append(known, s.SkillID)
	}

	var ps panics
	applied, bad := map[int32]bool{}, 0
	for i, skill := range skills {
		for _, mobID := range []int32{45005, 45065, 45029, 45040} {
			if w.deps.Npcs.Get(mobID) == nil {
				continue
			}
			n := w.npc(t, mobID, sweepX+2, sweepY)
			n.MaxHP, n.HP, n.MR = 1_000_000, 1_000_000, 0
			label := fmt.Sprintf("技能 %d %s 對 %s", skill.SkillID, skill.Name, n.Name)
			for k := range 40 {
				readyCaster(t, w, p, int16((i+k)%7), known)
				p.ElfAttr = []int16{0, 1, 2, 4, 8}[k%5]
				p.X, p.Y = sweepX+1, sweepY
				if id := int32(skill.ItemConsumeID); id != 0 && w.deps.Items.Get(id) != nil {
					give(t, w.deps, p, id, 1000)
				}
				n.HP, n.Dead = n.MaxHP, false
				// 前半保留既有狀態測重複施放，後半每次清乾淨讓抗性判定重新擲骰
				if k >= 20 {
					n.Paralyzed, n.Sleeped, n.ActiveDebuffs = false, false, nil
				}
				ps.run(label, func() {
					w.skill.QueueSkill(handler.SkillRequest{
						SessionID: p.SessionID, SkillID: skill.SkillID, TargetID: n.ID,
						TargetX: n.X, TargetY: n.Y, MapID: int32(sweepMap),
					})
					w.skill.Update(200 * time.Millisecond)
				})
				w.drain()
			}
			if len(n.ActiveDebuffs) > 0 {
				applied[skill.SkillID] = true
			}
			ps.run(label, func() {
				for range 60000 { // 變形術持續 7200 秒
					if len(n.ActiveDebuffs) == 0 {
						break
					}
					tickNpcDebuffs(n, w.deps.World, w.deps)
				}
			})
			if (n.Paralyzed || n.Sleeped || len(n.ActiveDebuffs) > 0) && bad < 15 {
				bad++
				t.Errorf("%s：到期後仍有 麻痺=%v 沉睡=%v debuff=%v", label, n.Paralyzed, n.Sleeped, n.ActiveDebuffs)
			}
			w.deps.World.RemoveNpc(n.ID)
			w.drain()
		}
	}
	if len(applied) == 0 {
		t.Fatal("沒有任何技能讓怪物帶狀態")
	}
	t.Logf("%d 個技能讓怪物帶狀態", len(applied))
	ps.report(t)
}
