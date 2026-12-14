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

// checkVitals 檢查角色的 HP/MP 不變量。
func checkVitals(t *testing.T, label string, p *world.PlayerInfo) {
	t.Helper()
	if p.HP < 0 || p.MP < 0 {
		t.Errorf("%s：HP=%d MP=%d", label, p.HP, p.MP)
	}
	if !p.Dead && p.HP > p.MaxHP {
		t.Errorf("%s：HP=%d 超過上限 %d", label, p.HP, p.MaxHP)
	}
}

// TestSweepCastEverySkill 讓每個技能分別對自己、玩家、怪物、屍體與地面施放，
// 確認不會 panic，且 HP/MP 保持合理。
func TestSweepCastEverySkill(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	other := w.player(t, 2, "乙")
	mob := w.npc(t, 45005, sweepX+2, sweepY+1)
	undead := w.npc(t, 45065, sweepX+3, sweepY)

	skills := w.deps.Skills.All()
	slices.SortFunc(skills, func(a, b *data.SkillInfo) int { return int(a.SkillID - b.SkillID) })
	known := make([]int32, 0, len(skills))
	for _, s := range skills {
		known = append(known, s.SkillID)
	}

	reset := func(class int16) {
		for _, pl := range []*world.PlayerInfo{p, other} {
			resetPlayer(pl, class)
			pl.KnownSpells = known
			pl.HP, pl.MP = 1000, 1000
			pl.Level, pl.Intel, pl.SP, pl.HitMod = 70, 40, 20, 40
			give(t, w.deps, pl, world.AdenaItemID, 1_000_000)
			// 常見的施法材料
			for _, id := range []int32{40318, 40319, 40320, 40321, 49158, 49157, 40006, 41246} {
				if w.deps.Items.Get(id) != nil {
					give(t, w.deps, pl, id, 1000)
				}
			}
			give(t, w.deps, pl, 35, 1)
		}
		for _, n := range []*world.NpcInfo{mob, undead} {
			n.Dead, n.HP, n.MP = false, n.MaxHP, n.MaxMP
			n.Paralyzed, n.Sleeped, n.AggroTarget = false, false, 0
			n.ActiveDebuffs = nil
		}
	}

	targets := []struct {
		name  string
		setup func() int32
	}{
		{"自己", func() int32 { return p.CharID }},
		{"玩家", func() int32 { return other.CharID }},
		{"受傷的血盟成員", func() int32 {
			other.HP, other.ClanID, p.ClanID = 100, 7, 7
			return other.CharID
		}},
		{"受控玩家", func() int32 {
			other.PoisonType, other.Paralyzed = 1, true
			other.AddBuff(&world.ActiveBuff{SkillID: 26, TicksLeft: 100})
			return other.CharID
		}},
		{"死亡玩家", func() int32 {
			other.Dead, other.HP = true, 0
			return other.CharID
		}},
		{"怪物", func() int32 { return mob.ID }},
		{"不死怪物", func() int32 { return undead.ID }},
		{"死亡怪物", func() int32 {
			mob.Dead, mob.HP = true, 0
			return mob.ID
		}},
		{"地面", func() int32 { return 0 }},
	}

	var ps panics
	for i, skill := range skills {
		for j, target := range targets {
			reset(int16((i + j) % 7))
			if skill.ItemConsumeID != 0 {
				if w.deps.Items.Get(int32(skill.ItemConsumeID)) != nil {
					give(t, w.deps, p, int32(skill.ItemConsumeID), 1000)
				}
			}
			p.Bookmarks = []world.Bookmark{{ID: 1, Name: "家", X: sweepX, Y: sweepY, MapID: sweepMap}}
			req := handler.SkillRequest{
				SessionID: p.SessionID, SkillID: skill.SkillID, TargetID: target.setup(),
				TargetX: sweepX + 1, TargetY: sweepY, MapID: int32(sweepMap), BookmarkID: 1,
				SummonID: 45005, TargetName: other.Name, Text: "測試",
			}
			label := fmt.Sprintf("技能 %d %s 對%s", skill.SkillID, skill.Name, target.name)
			ps.run(label, func() {
				w.skill.QueueSkill(req)
				w.skill.Update(200 * time.Millisecond)
				w.combat.Update(200 * time.Millisecond)
				// 推進一段時間讓持續效果跳動後到期
				for range 3 {
					w.deps.Skill.TickPlayerBuffs(p)
					w.deps.Skill.TickPlayerBuffs(other)
				}
				for _, b := range p.ActiveBuffs {
					b.TicksLeft = 1
				}
				for _, b := range other.ActiveBuffs {
					b.TicksLeft = 1
				}
				w.deps.Skill.TickPlayerBuffs(p)
				w.deps.Skill.TickPlayerBuffs(other)
			})
			checkVitals(t, label, p)
			checkVitals(t, label, other)
			w.drain()
		}
		if t.Failed() {
			break
		}
	}
	ps.report(t)
}

// TestSweepMobSkills 讓每個有技能表的怪物實際跑一段 AI，確認不會 panic。
func TestSweepMobSkills(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	other := w.player(t, 2, "乙")

	var ps panics
	count := 0
	for npcID := int32(1); npcID < 200000; npcID++ {
		if w.deps.MobSkills.Get(npcID) == nil || w.deps.Npcs.Get(npcID) == nil {
			continue
		}
		count++
		resetPlayer(p, int16(count%7))
		resetPlayer(other, int16((count+1)%7))
		n := w.npc(t, npcID, sweepX+2, sweepY+2)
		n.Impl = "L1Monster"
		label := fmt.Sprintf("怪物 %d %s", npcID, n.Name)
		ps.run(label, func() {
			for i := range 60 {
				p.HP, p.MP, p.Dead = p.MaxHP, p.MaxMP, false
				other.HP, other.Dead = other.MaxHP, false
				n.AggroTarget = p.SessionID
				n.AttackTimer, n.MoveTimer = 0, 0
				// 半途把怪物打到殘血，觸發以 HP 為條件的技能
				if i == 30 {
					n.HP = max(1, n.MaxHP/10)
				}
				if i%5 == 0 {
					n.MobSkillDelayTicks = nil
					p.ActiveBuffs, p.Paralyzed, p.Sleeped, p.Silenced = nil, false, false, false
				}
				w.npcAI.Update(200 * time.Millisecond)
				w.drain()
				if n.Dead {
					break
				}
			}
		})
		for _, x := range w.deps.World.NpcList() {
			w.deps.World.RemoveNpc(x.ID)
		}
		checkVitals(t, label, p)
		w.drain()
		if t.Failed() {
			break
		}
	}
	if count == 0 {
		t.Fatal("沒有任何怪物技能")
	}
	t.Logf("跑了 %d 種怪物", count)
	ps.report(t)
}

// TestSweepMobSkillDispatch 直接執行每一筆怪物技能，涵蓋 AI 隨機挑選不到的分支。
func TestSweepMobSkillDispatch(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	other := w.player(t, 2, "乙")
	// 玩家身上的防禦狀態，影響傷害與狀態是否生效
	defenses := []int32{0, 91, 68, 31, 134, 78, 157, 87, 50}

	var ps panics
	i := 0
	for npcID := int32(1); npcID < 200000; npcID++ {
		skills := w.deps.MobSkills.Get(npcID)
		if skills == nil || w.deps.Npcs.Get(npcID) == nil {
			continue
		}
		for _, sk := range skills {
			i++
			resetPlayer(p, int16(i%7))
			resetPlayer(other, int16((i+1)%7))
			if id := defenses[i%len(defenses)]; id != 0 {
				p.AddBuff(&world.ActiveBuff{SkillID: id, TicksLeft: 100})
				p.AbsoluteBarrier = id == 78
			}
			equipFixture(t, w, p)
			n := w.npc(t, npcID, sweepX+2, sweepY+1)
			friend := w.npc(t, npcID, sweepX+3, sweepY+1)
			friend.HP = 1
			label := fmt.Sprintf("怪物 %d %s 技能 %d type %d", npcID, n.Name, sk.SkillID, sk.Type)
			ps.run(label, func() {
				s := w.npcAI
				if sk.Type == 1 {
					s.executeNpcPhysicalSkill(n, p, sk.ActID, sk.GfxID, sk.Leverage, sk.Range, sk.AreaWidth, sk.AreaHeight)
				}
				s.executeNpcSkill(n, p, sk.SkillID, sk.ActID, sk.GfxID, sk.Leverage)
				s.executeNpcSelfSkill(n, sk.SkillID, sk.GfxID, sk.Leverage)
				s.executeNpcCompanionSkillLikeJava(n, friend, sk.SkillID, sk.GfxID, sk.Leverage)
				if sk.SummonID != 0 {
					s.executeNpcSummon(n, sk.SummonID, sk.SummonMin, sk.SummonMax, sk.GfxID)
					s.executeNpcSpawnEffectLikeJava(n, sk.SummonID, sk.Leverage, sk.ActID)
				}
				if sk.PolyID != 0 {
					s.executeNpcPolyLikeJava(n, sk.PolyID, sk.ActID)
				}
			})
			checkVitals(t, label, p)
			checkVitals(t, label, other)
			for _, x := range w.deps.World.NpcList() {
				w.deps.World.RemoveNpc(x.ID)
			}
			w.drain()
		}
		if t.Failed() {
			break
		}
	}
	ps.report(t)
}

// equipFixture 讓角色穿上一件武器與數件防具，供耐久度與傷害減免路徑使用。
func equipFixture(t *testing.T, w *fullWorld, p *world.PlayerInfo) {
	t.Helper()
	for _, id := range []int32{35, 20016, 20085} {
		if w.deps.Items.Get(id) == nil {
			continue
		}
		it := give(t, w.deps, p, id, 1)
		handler.HandleUseItem(p.Session, reqBytes(it.ObjectID), w.deps)
	}
}

// TestSweepAttackWithEveryWeapon 用每一把武器打怪物與玩家直到分出結果。
func TestSweepAttackWithEveryWeapon(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	other := w.player(t, 2, "乙")

	mobs := []int32{45005, 45065, 45029, 45016, 45040}
	var ps panics
	n := 0
	for _, id := range allItemIDs(w.deps.Items) {
		info := w.deps.Items.Get(id)
		if info.Category != data.CategoryWeapon {
			continue
		}
		n++
		resetPlayer(p, int16(n%7))
		resetPlayer(other, int16((n+1)%7))
		p.Level, p.Str, p.Dex, p.HitMod, p.BowHitMod = 90, 35, 35, 60, 60
		p.DmgMod = 20
		weapon := give(t, w.deps, p, id, 1)
		weapon.EnchantLvl = int8(n % 12)
		for _, ammo := range []int32{40743, 40747} { // 箭與飛刀
			if w.deps.Items.Get(ammo) != nil {
				give(t, w.deps, p, ammo, 10000)
			}
		}
		handler.HandleUseItem(p.Session, reqBytes(weapon.ObjectID), w.deps)
		var target *world.NpcInfo
		npcID := mobs[n%len(mobs)]
		if w.deps.Npcs.Get(npcID) == nil {
			npcID = 45005
		}
		target = w.npc(t, npcID, sweepX+2, sweepY)
		p.X, p.Y = sweepX+1, sweepY
		other.X, other.Y = sweepX+1, sweepY+1
		label := fmt.Sprintf("武器 %d %s", id, info.Name)
		ps.run(label, func() {
			for i := range 12 {
				melee := i%2 == 0
				targetID := target.ID
				if i%6 >= 4 {
					targetID = other.CharID
					other.HP, other.Dead = other.MaxHP, false
					if i == 11 {
						other.HP = 1
					}
				}
				p.HP, p.MP = p.MaxHP, p.MaxMP
				w.combat.QueueAttack(handler.AttackRequest{AttackerSessionID: p.SessionID, TargetID: targetID, IsMelee: melee})
				w.combat.Update(200 * time.Millisecond)
			}
		})
		checkVitals(t, label, p)
		checkVitals(t, label, other)
		checkInventory(t, label, p)
		for _, x := range w.deps.World.NpcList() {
			w.deps.World.RemoveNpc(x.ID)
		}
		w.drain()
		if t.Failed() {
			break
		}
	}
	ps.report(t)
}
