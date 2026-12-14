package system

// 排行榜、鬼屋、龍門與任務副本的流程。

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

func TestRankingBoards(t *testing.T) {
	w := newFullWorld(t)
	ws := w.deps.World
	s := NewRankingSystem(ws, w.deps)
	ws.Clans.AddClan(&world.ClanInfo{ClanID: 5, ClanName: "王國", Members: map[int32]*world.ClanMember{}})
	for i := int32(1); i <= 12; i++ {
		p := w.player(t, i, "玩家"+string(rune('A'+i-1)))
		p.Level, p.ClassType = int16(i), int16(i%2)
		p.KillCount, p.DeathCount = i, 13-i
		give(t, w.deps, p, world.AdenaItemID, i*100)
		if i <= 3 {
			p.ClanID = 5
			ws.Clans.AddMember(5, &world.ClanMember{CharID: i, CharName: p.Name})
		}
	}
	for range rankingUpdateTicks {
		s.Update(0)
	}
	if top := s.GetHeroAll(); len(top) != RankingMax || top[0].Value != 12 {
		t.Fatalf("等級榜 %v", top)
	}
	if !s.IsHero("玩家L") || len(s.GetHeroClass(0)) != RankingClassMax || s.GetHeroClass(99) != nil {
		t.Fatal("職業榜")
	}
	if c := s.GetClanRanking(); len(c) != 1 || c[0].Value != 3 {
		t.Fatalf("血盟榜 %v", c)
	}
	if s.GetKillRanking()[0].Value != 12 || s.GetDeathRanking()[0].Value != 12 || s.GetWealthRanking()[0].Value != 1200 {
		t.Fatal("擊殺、死亡、財富榜")
	}
	if got := FormatEntries(s.GetWealthRanking()); got[0] != "玩家L,1200" {
		t.Fatalf("格式 %v", got[0])
	}
}

func TestHauntedHouse(t *testing.T) {
	w := newFullWorld(t)
	ws := w.deps.World
	hh := w.deps.HauntedHouse.(*HauntedHouseSystem)
	players := make([]*world.PlayerInfo, 11)
	for i := range players {
		players[i] = w.player(t, int32(i+1), "參加者"+string(rune('A'+i)))
	}
	join := func(p *world.PlayerInfo) { hh.AddMember(p.Session, p); w.drain() }
	tick := func(n int) {
		for range n {
			hh.Update(0)
		}
		w.drain()
	}

	for _, n := range []int{3, 6, 11} {
		for _, p := range players[:n] {
			join(p)
			join(p)
		}
		if len(hh.members) != min(n, 10) || players[0].MapID != 5140 {
			t.Fatalf("報名人數 %d", len(hh.members))
		}
		hh.OnGoalReached(players[0].Session, players[0]) // 準備期抵達不算
		tick(hhReadyTicks)
		join(players[10]) // 遊戲中不可報名
		winners := hh.winners
		for i := range winners {
			hh.OnGoalReached(players[i].Session, players[i])
			hh.OnGoalReached(players[i].Session, players[i])
		}
		w.drain()
		if hh.status != hhStatusNone {
			t.Fatalf("%d 人：應已結束", n)
		}
		for i, p := range players[:winners] {
			if p.MapID != 4 || total(p, 41308) == 0 {
				t.Fatalf("%d 人：第 %d 名未獲獎", n, i+1)
			}
		}
	}

	// 超時、中途離開
	join(players[0])
	join(players[1])
	tick(hhReadyTicks)
	hh.RemoveOnDisconnect(players[1])
	ws.RemovePlayer(players[2].SessionID)
	tick(hhPlayingTicks)
	if hh.status != hhStatusNone || players[0].MapID != 4 {
		t.Fatal("超時應送回")
	}
}

func TestDragonDoorKeepers(t *testing.T) {
	w := newFullWorld(t)
	ws := w.deps.World
	dd := w.deps.DragonDoor.(*DragonDoorSystem)
	p := w.player(t, 1, "甲")
	run := func(n int) {
		for range n {
			dd.Update(0)
		}
		w.drain()
	}
	run(1)
	dd.SpawnKeeper(p.Session, p, 12345)

	// 走到定點的守門人：從目標旁出發
	for id, profile := range keeperProfiles {
		if profile.walking {
			p.X, p.Y = profile.targetX-3, profile.targetY
		}
		dd.SpawnKeeper(p.Session, p, id)
	}
	if a, b, c := dd.GetAvailableCounts(); a != 5 || b != 5 || c != 5 {
		t.Fatalf("剩餘數量 %d %d %d", a, b, c)
	}
	run(200)
	for _, k := range dd.keepers {
		if npc := ws.GetNpc(k.npcObjID); npc != nil {
			npc.Dead = true // 擊殺型守門人
		}
	}
	run(2)
	if a, b, c := dd.GetAvailableCounts(); a != 6 || b != 6 || c != 6 {
		t.Fatalf("結束後 %d %d %d", a, b, c)
	}

	// 時間到自動移除
	dd.SpawnKeeper(p.Session, p, 70934)
	dd.keepers[0].lifetime = 1
	run(1)
	if len(dd.keepers) != 0 {
		t.Fatal("逾時應移除")
	}
}

// TestEveryDungeonCanBeClearedAndLeft 每個副本都能進場、清光、離場，且怪物不殘留。
func TestEveryDungeonCanBeClearedAndLeft(t *testing.T) {
	w := newFullWorld(t)
	ws := w.deps.World
	dungeons, err := data.LoadDungeonTable(yamlDir + "quest_dungeons.yaml")
	if err != nil {
		t.Fatal(err)
	}
	quest := NewQuestWorldSystem(ws, dungeons, w.deps)
	p := w.player(t, 1, "甲")
	for _, def := range dungeons.All() {
		resetPlayer(p, 0)
		p.ShowID, p.Inv = 0, world.NewInventory()
		p.Level = 60
		if e := def.Entry; e != nil {
			p.Level = max(int16(e.MinLevel), 1)
			for class := range int16(7) {
				if e.ClassMask == 0 || e.ClassMask&(1<<class) != 0 {
					p.ClassType = class
					break
				}
			}
			for _, req := range e.RequiredItems {
				give(t, w.deps, p, req.ItemID, req.Count)
			}
		}
		inst := quest.Enter(p, def.ID)
		if inst == nil {
			t.Errorf("副本 %d %s 無法進入", def.ID, def.Name)
			continue
		}
		if quest.Get(inst.ID) != inst || !quest.IsQuest(inst.ID) {
			t.Errorf("副本 %d 查不到實例", def.ID)
		}
		quest.Join(p, inst.ID)
		spawned := len(inst.Npcs())
		for range 200 {
			for _, id := range inst.Npcs() {
				if npc := ws.GetNpc(id); npc != nil && !npc.Dead {
					npc.Dead, npc.HP = true, 0
					quest.OnNpcDeath(npc)
				}
			}
			quest.Update(0)
			w.drain()
		}
		quest.Exit(p)
		w.drain()
		if quest.Count() != 0 {
			t.Errorf("副本 %d %s（%d 隻怪）離場後實例未清除", def.ID, def.Name, spawned)
		}
	}
	for _, npc := range ws.NpcList() {
		if npc.ShowID != 0 && !npc.Dead {
			t.Errorf("副本怪 %d 殘留（show %d）", npc.NpcID, npc.ShowID)
		}
	}
}
