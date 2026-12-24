package system

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
)

// 對齊 l1j-tw 補上技能的怪物，以及各自的技能數量。
var alignedMobSkills = map[int32]int{
	45099: 1, 45103: 1, 45172: 1, 45219: 1, 45550: 2, 81081: 2, 81233: 1, 81312: 1, 81313: 1, 81314: 2, 81315: 1,
	46082: 1, 46083: 1, 46084: 1, 46085: 1, 46086: 1, 46087: 1, 46088: 1, 46089: 1, 46090: 1, 46091: 1,
	46093: 2, 46094: 1, 46095: 1, 46096: 2, 46129: 1, 46140: 1,
	81323: 3, 81324: 3, 81325: 3, 81326: 3, 81331: 1, 81332: 1, 81333: 1, 81336: 2,
	81337: 3, 81338: 3, 81339: 3, 81340: 3, 81341: 3, 81343: 1,
	95006: 1, 95007: 1, 95008: 1, 95009: 1, 95010: 1, 95011: 1, 95014: 1, 95015: 1, 95016: 1, 95017: 1,
	97000: 1, 97001: 1, 97002: 1, 97003: 2, 97004: 1, 97005: 1,
	// 原本就有技能，再補上少的那一個
	45301: 3, 45391: 3, 45393: 3, 45394: 3, 45400: 3, 45450: 3, 45451: 3, 45526: 2, 45575: 2, 45580: 3, 45582: 2, 45593: 3,
	45619: 4, 45620: 3, 45628: 2, 45643: 3, 45899: 2, 70848: 2, 97034: 2,
}

// 每一種怪物都會在 AI 流程裡用出技能，而且看得到效果：受傷、異常狀態、毒雲或召喚。
func TestAlignedMobsUseSkills(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	noEffect := []int32{81333} // 束縛術在 l1j-tw 也只有施法動作
	for id, count := range alignedMobSkills {
		skills := w.deps.MobSkills.Get(id)
		if len(skills) != count {
			t.Errorf("%d 有 %d 個技能，應為 %d", id, len(skills), count)
			continue
		}
		for _, sk := range skills {
			if sk.SkillID != 0 && w.deps.Skills.Get(int32(sk.SkillID)) == nil || sk.SummonID != 0 && w.deps.Npcs.Get(sk.SummonID) == nil {
				t.Errorf("%d 的技能或召喚對象不存在：%+v", id, sk)
			}
			if !mobSkillWorks(t, w, p, id, sk) && !slices.Contains(noEffect, id) && sk.SkillID != 20009 {
				t.Errorf("%d 的技能 %+v 沒有效果", id, sk)
			}
		}
	}
}

// mobSkillWorks 讓怪物只會這一個技能，站在能觸發的距離跑 AI，回報有沒有產生效果。
func mobSkillWorks(t *testing.T, w *fullWorld, p *world.PlayerInfo, id int32, sk data.MobSkill) bool {
	t.Helper()
	resetPlayer(p, 1)
	w.inField(t, p)
	p.HP, p.MaxHP = 1_000_000, 1_000_000
	dist := int32(1)
	if sk.TriggerRange > 0 {
		dist = int32(sk.TriggerRange)
	}
	x, y, ok := int32(0), int32(0), false
	for h := range 8 { // 找一個看得到玩家的方向
		x, y = p.X+dist*npcHeadingDX[h], p.Y+dist*npcHeadingDY[h]
		if ok = w.deps.MapData.HasLineOfSight(p.MapID, x, y, p.X, p.Y); ok {
			break
		}
	}
	if !ok {
		t.Fatalf("找不到距離 %d 又看得到玩家的位置", dist)
	}
	mob := w.npc(t, id, x, y)
	mob.AggroTarget = p.SessionID
	AddHate(mob, p.SessionID, 1)
	if sk.TriggerHP > 0 {
		mob.HP = max(1, mob.MaxHP*int32(sk.TriggerHP)/100)
	}
	defer func() {
		for _, n := range w.deps.World.NpcList() {
			w.deps.World.RemoveNpc(n.ID)
		}
		for _, e := range w.deps.World.GroundEffectList() {
			w.deps.World.RemoveGroundEffect(e.ID)
		}
	}()

	uses := 0
	for range 60_000 { // 攻擊範圍內要連過兩次觸發機率，5% 的技能平均四百次攻擊才用一次
		mob.MP = mob.MaxMP
		w.deps.World.UpdateNpcPosition(mob.ID, x, y, 0)
		hp, npcs, clouds := p.HP, len(w.deps.World.NpcList()), len(w.deps.World.GroundEffectList())
		used := mob.MobSkillUseCounts[sk.ActNo]
		w.npcAI.Update(200 * time.Millisecond)
		w.drain()
		if mob.MobSkillUseCounts[sk.ActNo] > used {
			if p.HP < hp || len(p.ActiveBuffs) > 0 || p.PoisonType != 0 || p.Paralyzed || p.CurseType != 0 ||
				len(w.deps.World.NpcList()) > npcs || len(w.deps.World.GroundEffectList()) > clouds {
				return true
			}
			if uses++; uses == 20 { // 物理技能可能揮空，異常狀態可能被抵抗
				return false
			}
		}
	}
	if uses == 0 {
		t.Errorf("%d 一直沒有用技能 %d", id, sk.ActNo)
	}
	return false
}

// 毒霧：毒雲落在面前 3×3 的格子，位置照 l1j-tw 的公式，八個方向都要對。
func TestPoisonMistCells(t *testing.T) {
	type cell struct{ x, y int32 }
	java := func(heading, i, j int32) cell { // L1SkillUse case 20011 的 locX、locY，實際位置是施法者座標減去它
		loc := [8]cell{
			{-1 + j, -1 * (-3 + i)}, {-1 * (2 + j - i), -1 * (-4 + j + i)}, {-1 * (3 - i), -1 + j}, {-1 * (4 - j - i), -1 * (2 + j - i)},
			{1 - j, -1 * (3 - i)}, {-1 * (-2 - j + i), -1 * (4 - j - i)}, {-1 * (-3 + i), 1 - j}, {-1 * (-4 + j + i), -1 * (-2 - j + i)},
		}[heading]
		return cell{-loc.x, -loc.y}
	}
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for heading := range int32(8) {
		w.inField(t, p)
		p.HP, p.MaxHP = 1_000_000, 1_000_000
		mob := w.npc(t, 45103, p.X-npcHeadingDX[heading], p.Y-npcHeadingDY[heading])
		mob.AggroTarget, mob.MP = p.SessionID, 10
		AddHate(mob, p.SessionID, 1)
		for range 100 {
			w.npcAI.Update(200 * time.Millisecond)
			w.drain()
		}
		got, want := map[cell]int{}, map[cell]int{}
		for _, e := range w.deps.World.GroundEffectList() {
			if e.NpcID != poisonMistNpc || e.TicksLeft != 50 || e.GfxID != 1263 {
				t.Errorf("毒雲不對：%+v", e)
			}
			got[cell{e.X - mob.X, e.Y - mob.Y}]++
			w.deps.World.RemoveGroundEffect(e.ID)
		}
		for i := range int32(3) {
			for j := range int32(3) {
				want[java(heading, i, j)]++
			}
		}
		if len(got) != 9 || !maps.Equal(got, want) {
			t.Errorf("方向 %d 的毒雲 %v，應為 %v", heading, got, want)
		}
		if mob.MP != 0 {
			t.Errorf("魔力只夠放一次，剩 %d", mob.MP)
		}
		w.deps.World.RemoveNpc(mob.ID)
	}
}

// 毒霧的毒每次 20 點，不是頭目毒雲的 100 點；絕對屏障、沉默與距離會擋下。
func TestPoisonMistDamageAndGuards(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	mob := w.npc(t, 45103, p.X+1, p.Y)
	cmd := scripting.AICommand{SkillID: mobSkillPoisonMist, ActID: 18}
	cast := func() bool { return w.npcAI.npcPoisonMist(mob, p, cmd) }

	p.AbsoluteBarrier = true
	if cast() {
		t.Error("絕對屏障應擋下")
	}
	p.AbsoluteBarrier = false
	mob.X = p.X + 4
	if cast() {
		t.Error("超過 3 格不能放")
	}
	mob.X = p.X + 1
	if len(w.deps.World.GroundEffectList()) != 0 || mob.MP != mob.MaxMP {
		t.Error("沒放成不應有毒雲，也不扣魔力")
	}
	if !cast() {
		t.Fatal("應放出毒霧")
	}
	clouds := NewGroundEffectSystem(w.deps.World, w.deps)
	for range 5 {
		clouds.Update(0)
	}
	if p.PoisonType != 1 || p.PoisonDmgAmount != 20 || p.PoisonDmgIntervalTicks != 15 {
		t.Errorf("中毒 種類=%d 傷害=%d 間隔=%d", p.PoisonType, p.PoisonDmgAmount, p.PoisonDmgIntervalTicks)
	}
}
