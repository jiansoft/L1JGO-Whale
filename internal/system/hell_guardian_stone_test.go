package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

func TestHellSentence(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for pk, seconds := range map[int32]int32{10: 300, 11: 600, 15: 1800} {
		p.PKCount, p.MapID = pk, 4
		sentenceToHell(p)
		tickHell(w.deps, p)
		if p.HellTime != seconds || p.MapID != handler.HellMapID || p.X != handler.HellX {
			t.Fatalf("PK %d：刑期 %d 位置 %d,%d", pk, p.HellTime, p.X, p.MapID)
		}
	}

	buffs := NewBuffTickSystem(w.deps.World, w.deps)
	p.HellTime = 2
	second := func() {
		for range 5 {
			buffs.Update(200 * time.Millisecond)
		}
		w.drain()
	}
	p.Dead, p.HP = true, 0
	second()
	if p.HellTime != 2 {
		t.Fatal("死亡期間不算時間")
	}
	w.deps.Death.ProcessRestart(p.Session, p)
	if p.MapID != handler.HellMapID || p.Dead {
		t.Fatalf("刑期未滿要在地獄復活：地圖 %d", p.MapID)
	}
	second()
	if p.HellTime != 1 || p.MapID != handler.HellMapID {
		t.Fatalf("剩 %d 秒，地圖 %d", p.HellTime, p.MapID)
	}
	second()
	town := w.deps.Towns.Get(townOrcishForest)
	if p.HellTime != 0 || p.MapID != town.MapID || p.X < 32730 || p.X > 32760 {
		t.Fatalf("時間到要放回燃柳村：%d,%d 地圖 %d", p.X, p.Y, p.MapID)
	}
	second()
	if p.HellTime != 0 {
		t.Fatal("沒有刑期時不動作")
	}
	w.deps.Towns = nil
	if x, _, _ := townReturn(w.deps, townOrcishForest); x == 0 {
		t.Fatal("沒有村莊資料時用一般重生點")
	}
}

func TestTenthKillGoesToHell(t *testing.T) {
	w := newFullWorld(t)
	killer, victim := w.player(t, 1, "兇手"), w.player(t, 2, "死者")
	w.inField(t, killer) // 村莊是安全區，不算 PK
	w.deps.World.UpdatePosition(victim.SessionID, killer.X+1, killer.Y, killer.MapID, 0)
	death := w.deps.Death.(*DeathSystem)
	kill := func() {
		victim.Dead = false
		death.KillPlayerBy(victim, killer)
		tickHell(w.deps, killer)
		w.drain()
	}
	killer.PKCount = 8
	kill()
	if killer.PKCount != 9 || killer.HellTime != 0 {
		t.Fatalf("第 9 次只警告：PK %d 刑期 %d", killer.PKCount, killer.HellTime)
	}
	kill()
	if killer.PKCount != 10 || killer.HellTime != 300 || killer.MapID != handler.HellMapID {
		t.Fatalf("第 10 次要下地獄：PK %d 刑期 %d", killer.PKCount, killer.HellTime)
	}
	killer.HellTime, killer.Lawful = 0, 32000
	kill()
	if killer.PKCount != 10 || killer.HellTime != 0 {
		t.Fatal("正義值夠高時不計 PK，也不下地獄")
	}
}

func TestElementalStones(t *testing.T) {
	w := newFullWorld(t)
	w.deps.Config.Gameplay.ElementalStoneAmount = 3
	s := NewElementalStoneSystem(w.deps.World, w.deps)
	run := func(n int) {
		for range n {
			s.Update(200 * time.Millisecond)
		}
	}
	for range 2000 {
		if len(s.stones) == 3 {
			break
		}
		run(stoneInterval)
	}
	if len(s.stones) != 3 {
		t.Fatalf("應放滿 3 顆：%d", len(s.stones))
	}
	for _, id := range s.stones {
		g := w.deps.World.GetGroundItem(id)
		if g == nil || g.ItemID != stoneItemID || !g.NoExpire || g.X < stoneX1 || g.X > stoneX2 || g.Y < stoneY1 || g.Y > stoneY2 {
			t.Fatalf("元素石位置不對：%+v", g)
		}
	}
	run(stoneInterval)
	w.deps.World.RemoveGroundItem(s.stones[0])
	run(stoneInterval * 3)
	if len(s.stones) != 3 {
		t.Fatal("放滿後休息時不重新整理")
	}
	run(stoneFullDelay)
	if g := w.deps.World.GetGroundItem(s.stones[0]); g == nil {
		t.Fatal("被撿走的要從清單移除")
	}

	// 沒有道具資料時不放
	before := len(s.stones)
	w.deps.Items = &data.ItemTable{}
	s.place()
	if len(s.stones) != before {
		t.Fatal("沒有道具資料時不放")
	}
	_ = s.Phase()
}

func TestGuardianGivesMaterialsToElves(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "妖精")
	resetPlayer(p, 2)
	p.Str, p.Con, p.HitMod = 100, 100, 100
	now := time.Now()
	beat := func(npc *world.NpcInfo, n int) {
		for range n {
			harvestGuardian(w.deps, p, npc, now)
			w.drain()
		}
	}

	ent := w.npc(t, npcEnt, p.X, p.Y+1)
	beat(ent, 2000)
	if countOf(p, itemEntBark) != 8 || countOf(p, itemEntBranch) != 66 || countOf(p, itemEntFruit) != 1 {
		t.Fatalf("樹皮 %d 樹枝 %d 水果 %d", countOf(p, itemEntBark), countOf(p, itemEntBranch), countOf(p, itemEntFruit))
	}
	now = now.Add(guardianRefill)
	beat(ent, 2000)
	if countOf(p, itemEntBark) != 16 {
		t.Fatalf("十分鐘後要補滿：%d", countOf(p, itemEntBark))
	}

	pan := w.npc(t, npcPan, p.X, p.Y+1)
	beat(pan, 500)
	if countOf(p, itemPanMane) != 30 {
		t.Fatalf("潘的鬃毛 %d", countOf(p, itemPanMane))
	}

	// 交給守護神的材料換成另一種
	arachne := w.npc(t, npcArachne, p.X, p.Y+1)
	beat(arachne, 5)
	if countOf(p, itemArachneWeb) != 0 {
		t.Fatal("沒有交材料就沒有網")
	}
	scripts := w.deps.NpcScript.(*NpcScriptSystem)
	branch := p.Inv.FindByItemID(itemEntBranch)
	if !scripts.FeedNpc(p.Session, p, arachne, branch, 10) || scripts.FeedNpc(p.Session, p, pan, branch, 10) {
		t.Fatal("芮克妮收樹枝，潘不收")
	}
	beat(arachne, 1)
	if countOf(p, itemArachneWeb) != 10 {
		t.Fatalf("網 %d", countOf(p, itemArachneWeb))
	}
	give(t, w.deps, p, itemMushroomJuice, 3)
	scripts.FeedNpc(p.Session, p, ent, p.Inv.FindByItemID(itemMushroomJuice), 3)
	barks := countOf(p, itemEntBark)
	beat(ent, 1)
	if countOf(p, itemEntBark) != barks+3 {
		t.Fatalf("蘑菇汁要換成樹皮：%d", countOf(p, itemEntBark)-barks)
	}

	// 背包滿了，材料留在守護神身上
	full := w.npc(t, npcPan, p.X, p.Y+1)
	p.Inv = world.NewInventory()
	for p.Inv.Size() < world.MaxInventorySize {
		give(t, w.deps, p, 1, 1)
	}
	beat(full, 200)
	if full.Stock[itemPanMane] != 30 {
		t.Fatalf("給不出去就不能扣：%d", full.Stock[itemPanMane])
	}

	// 實際空手攻擊：拿到材料、不造成傷害；拿武器就是一般攻擊
	p.Inv = world.NewInventory()
	target := w.npc(t, npcPan, p.X, p.Y+1)
	for range 100 {
		w.combat.processMeleeAttack(p.SessionID, target.ID)
	}
	w.drain()
	if countOf(p, itemPanMane) == 0 || target.HP != target.MaxHP {
		t.Fatalf("空手敲打：鬃毛 %d HP %d/%d", countOf(p, itemPanMane), target.HP, target.MaxHP)
	}
	wield(t, w.deps, p, 1)
	for range 30 {
		w.combat.processMeleeAttack(p.SessionID, target.ID)
	}
	w.drain()
	if target.HP == target.MaxHP {
		t.Fatal("拿武器攻擊會造成傷害")
	}
}

func TestGuardianAttacksIntruders(t *testing.T) {
	w := newFullWorld(t)
	elf := w.player(t, 1, "妖精")
	resetPlayer(elf, 2)
	npc := w.npc(t, npcEnt, elf.X, elf.Y+2)
	w.npcAI.tickGuardianAI(npc)
	npc.Paralyzed = true
	w.npcAI.tickGuardianAI(npc)
	npc.Paralyzed = false
	if npc.AggroTarget != 0 {
		t.Fatal("不攻擊妖精")
	}
	knight := w.player(t, 2, "騎士")
	drainSkillTestPackets(knight.Session)
	w.npcAI.Update(0)
	if npc.AggroTarget != knight.SessionID || !hasNpcChatPacket(drainSkillTestPackets(knight.Session), npc.ID, 2) {
		t.Fatalf("要警告並攻擊其他種族：%d", npc.AggroTarget)
	}
	knight.Dead = true
	for range 50 {
		w.npcAI.Update(0)
		w.drain()
	}
	if npc.AggroTarget != 0 {
		t.Fatalf("闖入者倒下後不應改打妖精：%d", npc.AggroTarget)
	}

	// 殺過同族的妖精會被追殺，死在守護神手上就一筆勾銷
	victim := w.player(t, 3, "同族")
	resetPlayer(victim, 2)
	w.deps.Death.(*DeathSystem).countPK(elf, victim)
	victim.X += 200
	w.drain()
	if !elf.Wanted() || !elf.ElfWanted() {
		t.Fatalf("殺了同族應被警衛和守護神記住：%v %v", elf.LastPK, elf.LastElfPK)
	}
	w.npcAI.tickGuardianAI(npc)
	if npc.AggroTarget != elf.SessionID {
		t.Fatalf("守護神應追殺殺過同族的妖精：%d", npc.AggroTarget)
	}
	elf.Lawful = maxLawful
	if w.deps.Death.(*DeathSystem).countPK(elf, victim); elf.Wanted() || !elf.ElfWanted() || elf.Lawful >= maxLawful {
		t.Errorf("正義值滿的兇手警衛不追殺，守護神照追：%v %v 正義值 %d", elf.LastPK, elf.LastElfPK, elf.Lawful)
	}
	elf.PKCount, elf.LastPK = 3, new(time.Now())
	killedByNpc(w.deps, elf, npc)
	if elf.LastElfPK != nil || !elf.Dead || elf.PKCount != 2 {
		t.Errorf("死在守護神手上：通緝=%v 倒下=%v PK=%d", elf.LastElfPK, elf.Dead, elf.PKCount)
	}
	knight.PKCount, knight.LastPK = 3, new(time.Now())
	knight.Dead = false
	killedByNpc(w.deps, knight, &world.NpcInfo{Impl: "L1Guard", Name: "警衛"})
	if knight.PKCount != 1 || knight.LastPK != nil {
		t.Errorf("死在警衛手上多抵一次 PK：PK=%d 通緝=%v", knight.PKCount, knight.LastPK)
	}
}
