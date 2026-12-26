package system

// PvP 近戰與遠程結算、警衛 AI。

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

func TestPvPAttackRules(t *testing.T) {
	w := newFullWorld(t)
	a := w.player(t, 1, "甲")
	b := w.player(t, 2, "乙")
	town := a.Y // 出生點在安全區
	w.inField(t, a)
	field := a.Y
	ws := w.deps.World
	pvp := w.deps.PvP

	reset := func(y int32) {
		resetPlayer(a, 1)
		resetPlayer(b, 1)
		ws.UpdatePosition(a.SessionID, sweepX, y, sweepMap, 0)
		ws.UpdatePosition(b.SessionID, sweepX+1, y, sweepMap, 0)
		a.Str, a.Dex, a.HitMod, a.BowHitMod, a.DmgMod, a.BowDmgMod = 35, 35, 100, 100, 30, 30
		b.HP, b.MaxHP = 100000, 100000
		a.HP, a.MaxHP = 100000, 100000
	}
	// hitMany 回傳乙與甲在多次攻擊後損失的 HP。
	hitMany := func(n int, attack func(x, y *world.PlayerInfo)) (lostB, lostA int32) {
		hpA, hpB := a.HP, b.HP
		for range n {
			attack(a, b)
			w.drain()
		}
		return hpB - b.HP, hpA - a.HP
	}

	for name, attack := range map[string]func(x, y *world.PlayerInfo){
		"近戰": pvp.HandlePvPAttack,
		"遠程": pvp.HandlePvPFarAttack,
	} {
		arm := func() {
			if name == "遠程" {
				give(t, w.deps, a, 40743, 1000)
			}
		}
		reset(field)
		arm()
		if lost, _ := hitMany(30, attack); lost <= 0 {
			t.Errorf("%s：野外應造成傷害", name)
		}
		if a.Inv.FindByItemID(40743) != nil && a.Inv.FindByItemID(40743).Count != 970 {
			t.Errorf("%s：30 次應耗 30 支箭，剩 %d", name, a.Inv.FindByItemID(40743).Count)
		}

		reset(town)
		arm()
		if lost, _ := hitMany(30, attack); lost != 0 {
			t.Errorf("%s：安全區內扣了 %d", name, lost)
		}

		reset(field)
		arm()
		b.AbsoluteBarrier = true
		if lost, _ := hitMany(30, attack); lost != 0 {
			t.Errorf("%s：絕對屏障下扣了 %d", name, lost)
		}

		reset(field)
		arm()
		b.ShowID = 9
		if lost, _ := hitMany(10, attack); lost != 0 {
			t.Errorf("%s：不同副本扣了 %d", name, lost)
		}

		reset(field)
		arm()
		b.Dead = true
		if lost, _ := hitMany(5, attack); lost != 0 {
			t.Errorf("%s：屍體扣了 %d", name, lost)
		}

		// 加傷與反傷狀態：睡眠被打醒、精準目標、破壞盔甲、痛苦的歡愉
		reset(field)
		arm()
		b.Sleeped, a.AttackView = true, true
		a.HP = 50000
		for _, id := range []int32{113, 112} {
			b.AddBuff(&world.ActiveBuff{SkillID: id, TicksLeft: 1000})
		}
		a.AddBuff(&world.ActiveBuff{SkillID: 218, TicksLeft: 1000})
		b.HP = b.MaxHP / 2
		if lost, _ := hitMany(30, attack); lost <= 0 || b.Sleeped {
			t.Errorf("%s：傷害=%d 仍在睡眠=%v", name, lost, b.Sleeped)
		}

		// 打死藍名玩家記一次 PK
		reset(field)
		arm()
		b.HP, b.Lawful = 1, 1000
		lawful := a.Lawful
		hitMany(30, attack)
		if !b.Dead || a.PKCount != 1 || a.Lawful >= lawful || a.Karma != 0 || !a.Wanted() {
			t.Errorf("%s PK：死亡=%v PK=%d 正義=%d 善惡=%d 通緝=%v", name, b.Dead, a.PKCount, a.Lawful, a.Karma, a.LastPK)
		}

		// 決鬥中擊殺不算 PK
		reset(field)
		arm()
		b.HP, b.Lawful = 1, 1000
		a.FightId, b.FightId = b.CharID, a.CharID
		hitMany(30, attack)
		if !b.Dead || a.PKCount != 0 {
			t.Errorf("%s 決鬥：死亡=%v PK=%d", name, b.Dead, a.PKCount)
		}
	}

	// 反擊屏障會把近戰傷害彈回攻擊者
	reset(field)
	b.AddBuff(&world.ActiveBuff{SkillID: 91, TicksLeft: 1000})
	handler.HandleUseItem(b.Session, reqBytes(give(t, w.deps, b, 35, 1).ObjectID), w.deps) // 反擊傷害依防守方武器計算
	if _, lost := hitMany(60, pvp.HandlePvPAttack); lost <= 0 {
		t.Error("反擊屏障應反彈傷害")
	}
	a.HP = 1
	hitMany(60, pvp.HandlePvPAttack)
	if !a.Dead {
		t.Error("反彈應能擊殺攻擊者")
	}

	// 沒有箭與超出射程都不造成傷害
	reset(field)
	if lost, _ := hitMany(5, pvp.HandlePvPFarAttack); lost != 0 {
		t.Errorf("沒有箭仍扣了 %d", lost)
	}
	wield(t, w.deps, a, 190) // 沙哈之弓不用箭
	if lost, _ := hitMany(30, pvp.HandlePvPFarAttack); lost <= 0 {
		t.Error("沙哈之弓沒有箭也要能射玩家")
	}
	give(t, w.deps, a, 40743, 10)
	ws.UpdatePosition(b.SessionID, sweepX+20, field, sweepMap, 0)
	if lost, _ := hitMany(5, pvp.HandlePvPFarAttack); lost != 0 || a.Inv.FindByItemID(40743).Count != 10 {
		t.Errorf("超出射程仍扣血或耗箭：%d", lost)
	}
}

func TestGuardChasesWantedPlayers(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	p.HP, p.MaxHP = 100000, 100000
	ws := w.deps.World

	guard := func(dx int32, ranged int16) *world.NpcInfo {
		n := w.npc(t, 45005, p.X+dx, p.Y)
		n.Impl, n.Ranged, n.HP, n.MaxHP = "L1Guard", ranged, 100000, 100000
		n.AtkDmg = 50
		return n
	}
	// 地圖資料由全部測試共用，移除怪物時要一併解除佔格，否則會擋住後面的視線
	remove := func(n *world.NpcInfo) {
		w.deps.MapData.SetImpassable(n.MapID, n.X, n.Y, false)
		ws.RemoveNpc(n.ID)
	}
	run := func(n *world.NpcInfo, ticks int) {
		for range ticks {
			w.npcAI.tickGuardAI(n)
			w.drain()
		}
	}

	g := guard(4, 1)
	run(g, 20)
	if g.AggroTarget != 0 || p.HP != p.MaxHP {
		t.Error("警衛不應攻擊一般玩家")
	}
	p.LastPK = new(time.Now())
	run(g, 500)
	if g.AggroTarget != p.SessionID || p.HP == p.MaxHP || chebyshev(g.X, g.Y, p.X, p.Y) > 1 {
		t.Errorf("通緝犯：目標=%d HP=%d 警衛距離=%d", g.AggroTarget, p.HP, chebyshev(g.X, g.Y, p.X, p.Y))
	}

	// 遠程警衛隔著距離攻擊
	// 找一段視線沒有被地形擋住的位置
	for md := w.deps.MapData; !md.HasLineOfSight(p.MapID, p.X+5, p.Y, p.X, p.Y) || !md.HasLineOfSight(p.MapID, p.X, p.Y, p.X+5, p.Y) || md.IsSafetyZone(p.MapID, p.X, p.Y); {
		if p.Y > sweepY+3000 {
			t.Fatal("找不到視線通暢的野外位置")
		}
		ws.UpdatePosition(p.SessionID, p.X, p.Y+1, p.MapID, 0)
	}
	p.HP = p.MaxHP
	archer := guard(5, 8)
	remove(g)
	run(archer, 600)
	if p.HP == p.MaxHP {
		t.Errorf("遠程警衛應能攻擊：目標=%d 警衛=(%d,%d) 玩家=(%d,%d) 冷卻=%d HP=%d/%d", archer.AggroTarget, archer.X, archer.Y, p.X, p.Y, archer.AttackTimer, p.HP, p.MaxHP)
	}
	defer remove(archer)

	// 目標死亡後走回崗位；離太遠直接傳回
	p.Dead = true
	home := archer.SpawnX
	ws.UpdateNpcPosition(archer.ID, home+5, archer.Y, 0)
	run(archer, 100)
	if archer.AggroTarget != 0 || chebyshev(archer.X, archer.Y, archer.SpawnX, archer.SpawnY) != 0 {
		t.Errorf("應回崗位：目標=%d 位置=(%d,%d) 崗位=(%d,%d)", archer.AggroTarget, archer.X, archer.Y, archer.SpawnX, archer.SpawnY)
	}
	ws.UpdateNpcPosition(archer.ID, home+40, archer.Y, 0)
	run(archer, 1)
	if archer.X != archer.SpawnX {
		t.Errorf("離崗太遠應直接傳回：X=%d", archer.X)
	}

	// 麻痺中的警衛不行動
	p.Dead, p.HP = false, p.MaxHP
	archer.Paralyzed = true
	run(archer, 20)
	if p.HP != p.MaxHP {
		t.Error("麻痺中不應攻擊")
	}
}
