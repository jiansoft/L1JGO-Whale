package system

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// questMove 是任務流程的一步：在 npc 面前送出 action；gather 是玩家自己打怪或開寶箱取得的道具。
type questMove struct {
	npc    int32
	action string
	gather []int32
	step   int32 // 執行後的步驟
}

// TestLevel45QuestCanBeFinished 讓七個職業從頭到尾走完 45 級試煉，完成後才能擴編血盟與結盟。
func TestLevel45QuestCanBeFinished(t *testing.T) {
	tests := []struct {
		class  int16
		reward int32
		moves  []questMove
	}{
		{0, 20287, []questMove{
			{70653, "quest 15 masha2", nil, 1}, {70783, "quest 17 meg2", nil, 2},
			{70783, "request royal family piece b", []int32{40573, 40574, 40575}, 3},
			{70653, "request ring of guardian", []int32{40586}, questDone},
		}},
		{1, 20318, []questMove{
			{70653, "quest 20 mashak2", nil, 1}, {70715, "quest 21 jimuk2", nil, 2}, {70711, "quest 23 giantk2", nil, 3},
			{70711, "request head part of ancient key", []int32{40537}, 4},
			{70653, "request belt of bravery", []int32{20026, 40593, 40597}, questDone},
		}},
		{2, 40546, []questMove{
			{70653, "quest 14 mashae2", nil, 1}, {70724, "quest 15 heit2", nil, 2},
			{70724, "request mystery shell", []int32{40602}, 3}, {70724, "quest 17 heit5", nil, 4},
			{70653, "request bag of masha", []int32{192}, questDone},
		}},
		{3, 40599, []questMove{
			{70763, "quest 18 talassmq2", nil, 1}, {81105, "quest 19 stoenm2", nil, 2},
			{81105, "request scroll about ancient evil", []int32{40189, 40542}, 3},
			{70763, "request magic bag of talass", nil, questDone},
		}},
		{4, 40553, []questMove{
			{70885, "quest 17 bluedikaq2", nil, 1}, {70904, "quest 18 assassin2", nil, 2}, {70744, "quest 19 roje12", nil, 3},
			{70744, "request mark of assassin", []int32{40584}, 4}, {70744, "quest 21 roje14", nil, 5},
			{70885, "request bluedikabag", []int32{40595}, questDone},
		}},
		{5, 21102, []questMove{
			{80136, "f", nil, 1}, {80145, "l", nil, 2}, {80145, "m", nil, 3},
			{80145, "n", slices.Repeat([]int32{49225}, 10), 4}, {80136, "g", nil, 5}, {80134, "b", nil, questDone},
		}},
		{6, 21100, []questMove{
			{80145, "e", nil, 1}, {81247, "a", []int32{49192, 49192, 49192}, 2}, {81248, "a", nil, 3}, {81249, "a", nil, 4},
			{80145, "f", nil, 5}, {81250, "a", nil, 6}, {81251, "a", nil, 7}, {81252, "a", nil, 8},
			{80145, "g", []int32{49202}, questDone},
		}},
	}
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for _, tt := range tests {
		t.Run(fmt.Sprintf("職業%d", tt.class), func(t *testing.T) {
			resetPlayer(p, tt.class)
			p.Str, p.Con = 60, 60
			p.SetQuestStep(1, questDone)
			p.SetQuestStep(2, questDone)
			for _, m := range tt.moves {
				npc := w.npc(t, m.npc, p.X, p.Y+1)
				w.deps.NpcScript.TalkNpcScript(p.Session, p, npc)
				for _, id := range m.gather {
					give(t, w.deps, p, id, 1)
				}
				if !w.deps.NpcScript.RunNpcScript(p.Session, p, npc, m.action, 0) || p.QuestStep(3) != m.step {
					t.Fatalf("NPC %d 的 %q 之後步驟=%d，預期 %d", m.npc, m.action, p.QuestStep(3), m.step)
				}
				w.deps.World.RemoveNpc(npc.ID)
				w.drain()
			}
			if countOf(p, tt.reward) != 1 {
				t.Fatalf("應得到獎勵 %d", tt.reward)
			}
		})
	}
}

// TestEveryQuestScriptRuns 以不同職業、等級、任務步驟執行全部對話與按鈕，背包不可出現負數。
func TestEveryQuestScriptRuns(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.deps.World.AddNpc(&world.NpcInfo{ID: 1, Dead: true})
	scripts := w.deps.NpcScripts
	names, takes := map[int32][]string{}, map[int32][]data.NpcScriptItem{}
	quests := map[int32][]int32{}
	scripts.Walk(func(root, n *data.NpcScript) {
		if root.Name != "" && len(root.NpcIDs) == 0 {
			return
		}
		for _, id := range root.NpcIDs {
			names[id] = append(append(names[id], n.Name), n.Names...)
			takes[id] = append(takes[id], n.Take...)
			if n.SetQuest != nil {
				quests[id] = append(quests[id], n.SetQuest.ID)
			}
		}
	})
	ran := 0
	for npcID, actions := range names {
		slices.Sort(actions)
		actions = slices.Compact(actions)
		for variant := range 6 {
			resetPlayer(p, int16(variant+int(npcID))%7)
			p.X, p.Y, p.MapID = sweepX, sweepY, sweepMap
			p.Str, p.Con = 200, 200
			p.Level = []int16{1, 14, 30, 46, 52, 75}[variant]
			p.Karma = []int32{0, 20000000, -20000000, 150000, -150000, 5000}[variant] / 2
			for i, q := range quests[npcID] {
				p.SetQuestStep(q, int32((variant+i)%5))
			}
			if variant%2 == 0 {
				give(t, w.deps, p, world.AdenaItemID, 5_000_000)
				for _, it := range takes[npcID] {
					if it.ItemID != world.AdenaItemID && countOf(p, it.ItemID) < it.Amount {
						give(t, w.deps, p, it.ItemID, it.Amount).Weight = 0
					}
				}
			}
			npc := &world.NpcInfo{ID: 900001, NpcID: npcID, X: p.X, Y: p.Y, MapID: p.MapID, Dead: true}
			w.deps.NpcScript.TalkNpcScript(p.Session, p, npc)
			for _, action := range actions {
				if w.deps.NpcScript.RunNpcScript(p.Session, p, npc, action, 0) {
					ran++
				}
				w.drain()
				for _, it := range p.Inv.Items {
					if it.Count <= 0 {
						t.Fatalf("NPC %d 的 %q：道具 %d 數量 %d", npcID, action, it.ItemID, it.Count)
					}
				}
			}
		}
	}
	if ran < 600 {
		t.Fatalf("只執行了 %d 個動作", ran)
	}
}

func TestNpcScriptEffects(t *testing.T) {
	const box, herb = 20383, 40405 // 軍馬頭盔、皮革
	item := func(id, n int32) []data.NpcScriptItem { return []data.NpcScriptItem{{ItemID: id, Amount: n}} }
	setKarma := int32(-1000000)
	tests := []struct {
		name   string
		script data.NpcScript
		setup  func(w *fullWorld, p *world.PlayerInfo)
		ok     func(w *fullWorld, p *world.PlayerInfo) bool
	}{
		{"收走並給予", data.NpcScript{Take: item(herb, 2), Give: item(world.AdenaItemID, 7)},
			func(w *fullWorld, p *world.PlayerInfo) { give(t, w.deps, p, herb, 3) },
			func(_ *fullWorld, p *world.PlayerInfo) bool {
				return countOf(p, herb) == 1 && countOf(p, world.AdenaItemID) == 7
			}},
		{"材料不足就中止", data.NpcScript{Take: item(herb, 2), Give: item(world.AdenaItemID, 7), Karma: 5, Do: []data.NpcScript{{Karma: 5}}}, nil,
			func(_ *fullWorld, p *world.PlayerInfo) bool {
				return p.Karma == 0 && countOf(p, world.AdenaItemID) == 0
			}},
		{"補到指定數量", data.NpcScript{Refill: item(herb, 10)},
			func(w *fullWorld, p *world.PlayerInfo) { give(t, w.deps, p, herb, 4) },
			func(_ *fullWorld, p *world.PlayerInfo) bool { return countOf(p, herb) == 10 }},
		{"全部賣掉", data.NpcScript{Sell: item(herb, 50)},
			func(w *fullWorld, p *world.PlayerInfo) { give(t, w.deps, p, herb, 4) },
			func(_ *fullWorld, p *world.PlayerInfo) bool {
				return countOf(p, herb) == 0 && countOf(p, world.AdenaItemID) == 200
			}},
		{"清掉道具", data.NpcScript{Discard: []int32{herb, 40406}},
			func(w *fullWorld, p *world.PlayerInfo) { give(t, w.deps, p, herb, 4) },
			func(_ *fullWorld, p *world.PlayerInfo) bool { return countOf(p, herb) == 0 }},
		{"指定強化值", data.NpcScript{Take: []data.NpcScriptItem{{ItemID: 5, Amount: 1, Enchant: 7}}, Karma: 1},
			func(w *fullWorld, p *world.PlayerInfo) {
				give(t, w.deps, p, 5, 1).EnchantLvl = 8
				give(t, w.deps, p, 5, 1).EnchantLvl = 7
			},
			func(_ *fullWorld, p *world.PlayerInfo) bool {
				return p.Karma == 1 && p.Inv.FindByItemID(5).EnchantLvl == 8
			}},
		{"強化值不符", data.NpcScript{Take: []data.NpcScriptItem{{ItemID: 5, Amount: 1, Enchant: 7}}, Karma: 1},
			func(w *fullWorld, p *world.PlayerInfo) { give(t, w.deps, p, 5, 1) },
			func(_ *fullWorld, p *world.PlayerInfo) bool { return p.Karma == 0 && countOf(p, 5) == 1 }},
		{"補充使用次數", data.NpcScript{Charge: &data.NpcScriptItem{ItemID: box, Amount: 50}},
			func(w *fullWorld, p *world.PlayerInfo) { give(t, w.deps, p, box, 1).ChargeCount = 1 },
			func(_ *fullWorld, p *world.PlayerInfo) bool { return p.Inv.FindByItemID(box).ChargeCount == 50 }},
		{"沒有道具可補充", data.NpcScript{Charge: &data.NpcScriptItem{ItemID: box, Amount: 50}}, nil,
			func(_ *fullWorld, p *world.PlayerInfo) bool { return p.Inv.Size() == 0 }},
		{"治療與加速", data.NpcScript{Heal: true, Haste: 100}, nil,
			func(_ *fullWorld, p *world.PlayerInfo) bool {
				return p.HP == p.MaxHP && p.MP == p.MaxMP && p.MoveSpeed == 1
			}},
		{"輔助魔法", data.NpcScript{Buffs: []int32{26}}, nil,
			func(_ *fullWorld, p *world.PlayerInfo) bool { return p.HasBuff(26) }},
		{"變身", data.NpcScript{Poly: &data.NpcScriptPoly{PolyID: 6180, Range: 5, Seconds: 60, Cause: 8}}, nil,
			func(_ *fullWorld, p *world.PlayerInfo) bool { return p.TempCharGfx >= 6180 && p.TempCharGfx < 6185 }},
		{"解除變身", data.NpcScript{Poly: &data.NpcScriptPoly{}},
			func(w *fullWorld, p *world.PlayerInfo) { w.deps.Polymorph.DoPoly(p, 4002, 60, data.PolyCauseNPC) },
			func(_ *fullWorld, p *world.PlayerInfo) bool { return p.TempCharGfx == 0 }},
		{"覺醒中不可變身", data.NpcScript{Poly: &data.NpcScriptPoly{PolyID: 6180, Seconds: 60}},
			func(_ *fullWorld, p *world.PlayerInfo) { p.AddBuff(&world.ActiveBuff{SkillID: 185, TicksLeft: 100}) },
			func(_ *fullWorld, p *world.PlayerInfo) bool { return p.TempCharGfx < 6180 }},
		{"經驗值", data.NpcScript{Exp: 125}, func(_ *fullWorld, p *world.PlayerInfo) { p.Level = 1 },
			func(_ *fullWorld, p *world.PlayerInfo) bool { return p.Level == 2 }},
		{"升一級", data.NpcScript{NextExp: true}, func(w *fullWorld, p *world.PlayerInfo) {
			p.Level, p.Exp = 7, int32(w.deps.Scripting.ExpForLevel(7))
		}, func(_ *fullWorld, p *world.PlayerInfo) bool { return p.Level == 8 }},
		{"直接設定友好度", data.NpcScript{SetKarma: &setKarma}, nil,
			func(_ *fullWorld, p *world.PlayerInfo) bool { return p.Karma == -1000000 }},
		{"訊息", data.NpcScript{Msg: 1127, Karma: 1}, nil, func(_ *fullWorld, p *world.PlayerInfo) bool { return p.Karma == 1 }},
		{"寵物", data.NpcScript{Take: item(world.AdenaItemID, 100), Pet: &data.NpcScriptPet{NpcID: 45042, Level: 5}},
			func(w *fullWorld, p *world.PlayerInfo) { give(t, w.deps, p, world.AdenaItemID, 100) },
			func(_ *fullWorld, p *world.PlayerInfo) bool {
				return countOf(p, petCollarNormal) == 1 && countOf(p, world.AdenaItemID) == 0
			}},
		{"背包滿不能買寵物", data.NpcScript{Take: item(world.AdenaItemID, 100), Pet: &data.NpcScriptPet{NpcID: 45042, Level: 5}},
			func(w *fullWorld, p *world.PlayerInfo) {
				give(t, w.deps, p, world.AdenaItemID, 100)
				for p.Inv.Size() < world.MaxInventorySize {
					give(t, w.deps, p, 4, 1).Weight = 0
				}
			},
			func(_ *fullWorld, p *world.PlayerInfo) bool { return countOf(p, world.AdenaItemID) == 100 }},
		{"未知寵物", data.NpcScript{Pet: &data.NpcScriptPet{NpcID: 1, Level: 5}}, nil,
			func(_ *fullWorld, p *world.PlayerInfo) bool { return p.Inv.Size() == 0 }},
		{"未知祝福", data.NpcScript{Bless: &data.NpcScriptBless{SkillID: 1, Seconds: 5}}, nil,
			func(_ *fullWorld, p *world.PlayerInfo) bool { return !p.HasBuff(1) }},
		{"可以退回步驟", data.NpcScript{SetQuest: &data.NpcScriptQuest{ID: 5, Step: 0, Back: true}},
			func(_ *fullWorld, p *world.PlayerInfo) { p.SetQuestStep(5, 3) },
			func(_ *fullWorld, p *world.PlayerInfo) bool { return p.QuestStep(5) == 0 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newFullWorld(t)
			p := w.player(t, 1, "甲")
			if tt.setup != nil {
				tt.setup(w, p)
			}
			tt.script.NpcIDs = []int32{70009}
			w.useScripts(t, tt.script)
			npc := w.npc(t, 70009, p.X, p.Y+1)
			if !w.deps.NpcScript.RunNpcScript(p.Session, p, npc, "go", 0) {
				t.Fatal("腳本應該執行")
			}
			if !tt.ok(w, p) {
				t.Fatalf("結果不符：Karma=%d Level=%d gfx=%d HP=%d 背包=%d", p.Karma, p.Level, p.TempCharGfx, p.HP, p.Inv.Size())
			}
			w.drain()
		})
	}
}

func TestDragonBlessings(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	hp := p.MaxHP
	applyBless(w.deps, p, skillBlessCray, 2400)
	applyBless(w.deps, p, skillBlessCray, 2400) // 重複取得不可疊加
	if p.MaxHP != hp+100 || p.GetBuff(skillBlessCray).TicksLeft != 2400*5 {
		t.Fatalf("卡瑞的祝福 MaxHP=%d", p.MaxHP)
	}
	applyBless(w.deps, p, skillBlessSaell, 2400)
	if p.HasBuff(skillBlessCray) || p.MaxHP != hp+80 {
		t.Fatalf("兩種祝福只能擇一 MaxHP=%d", p.MaxHP)
	}
	applyBless(w.deps, p, skillBrandYahee, 1020)
	applyBless(w.deps, p, skillBrandBarlog, 1020)
	if !p.HasBuff(skillBrandYahee) || !p.HasBuff(skillBrandBarlog) {
		t.Fatal("應有烙印")
	}
}

func TestKarmaLevels(t *testing.T) {
	for _, tt := range []struct{ karma, level, percent int32 }{
		{0, 0, 0}, {9999, 0, 0}, {10000, 1, 0}, {15000, 1, 50}, {-15000, -1, 50}, {500000, 4, 0},
		{10000000, 8, 0}, {maxKarma, 8, 100}, {-maxKarma, -8, 100},
	} {
		if l, pc := karmaLevel(tt.karma), karmaPercent(tt.karma); l != tt.level || pc != tt.percent {
			t.Errorf("karma %d：階段 %d 進度 %d，預期 %d、%d", tt.karma, l, pc, tt.level, tt.percent)
		}
	}
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.deps.Config.Rates.KarmaRate = 2
	addKarma(w.deps, p, 100)
	if p.Karma != 200 {
		t.Fatalf("應乘上倍率：%d", p.Karma)
	}
	p.Karma = maxKarma
	addKarma(w.deps, p, 2_000_000_000)
	if p.Karma != maxKarma {
		t.Fatalf("不可超過上限：%d", p.Karma)
	}
	w.deps.Config = nil
	if karmaRate(w.deps) != 1 {
		t.Fatal("沒有設定時倍率為 1")
	}
}

func TestScriptPagesAndVars(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	p.Karma = 15000
	run := &scriptRun{s: w.deps.NpcScript.(*NpcScriptSystem), sess: p.Session, player: p, npc: w.npc(t, 70009, p.X, p.Y+1)}
	id, args := run.page(&data.NpcScriptHtml{ID: "horosa{3-3}", Args: []string{"$name", "$karma", "x"}})
	if id != "horosa3" || !slices.Equal(args, []string{"甲", "50", "x"}) {
		t.Fatalf("%q %v", id, args)
	}
	if id, _ := run.page(&data.NpcScriptHtml{ID: "bad{x}"}); id != "bad{x}" {
		t.Fatalf("範圍寫錯時照原樣送出：%q", id)
	}

	clan := &world.ClanInfo{ClanID: 5, LeaderID: p.CharID, HasCastle: 2, Members: map[int32]*world.ClanMember{}}
	if run.ScriptValue("clan_leader", 0) != 0 {
		t.Fatal("沒有血盟")
	}
	w.deps.World.Clans.AddClan(clan)
	p.ClanID, p.Lawful, p.Sex, p.ClassID = 5, -5, 1, 61
	for _, tt := range []struct {
		name string
		arg  int32
		want int64
	}{
		{"clan_leader", 0, 1}, {"castle", 2, 1}, {"castle", 3, 0}, {"lawful", 0, -5}, {"sex", 0, 1}, {"poly", 0, 61},
		{"players_on_map", int32(p.MapID), 1}, {"players_on_map", 9999, 0}, {"polymorphed", 0, 0}, {"rand", 1, 0}, {"unknown", 0, 0},
	} {
		if got := run.ScriptValue(tt.name, tt.arg); got != tt.want {
			t.Errorf("%s(%d) = %d，預期 %d", tt.name, tt.arg, got, tt.want)
		}
	}
	if n := run.ScriptValue("night", 0); n != 0 && n != 1 {
		t.Errorf("night = %d", n)
	}
}

func TestTalkScripts(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	table, err := data.NewNpcScriptTable(data.NpcScriptFile{Talks: []data.NpcScript{
		{NpcIDs: []int32{70009}, When: "level >= 50", First: []data.NpcScript{{When: "level >= 60", Html: &data.NpcScriptHtml{ID: "hi"}}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	w.deps.NpcScripts = table
	npc, other := w.npc(t, 70009, p.X, p.Y+1), w.npc(t, 70010, p.X, p.Y+1)
	for _, tt := range []struct {
		npc   *world.NpcInfo
		level int16
		want  bool
	}{{npc, 60, true}, {npc, 55, false}, {npc, 10, false}, {other, 60, false}} {
		p.Level = tt.level
		if got := w.deps.NpcScript.TalkNpcScript(p.Session, p, tt.npc); got != tt.want {
			t.Errorf("NPC %d 等級 %d：%v", tt.npc.NpcID, tt.level, got)
		}
	}
}

// TestNpcScriptPrefersExactCase 同一個 NPC 同時有 "A" 與 "a" 時要分得開，只有其中一個時不分大小寫。
func TestNpcScriptPrefersExactCase(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.useScripts(t, data.NpcScript{NpcIDs: []int32{70009}, First: []data.NpcScript{
		{Name: "A", Karma: 1}, {Name: "a", Karma: 10}, {Names: []string{"b", "c"}, Karma: 100},
	}})
	npc := w.npc(t, 70009, p.X, p.Y+1)
	for _, tt := range []struct {
		action string
		want   int32
	}{{"a", 10}, {"A", 1}, {"C", 100}, {"x", 0}} {
		p.Karma = 0
		if ok := w.deps.NpcScript.RunNpcScript(p.Session, p, npc, tt.action, 0); ok != (tt.want != 0) || p.Karma != tt.want {
			t.Errorf("%q：執行=%v 友好度=%d", tt.action, ok, p.Karma)
		}
	}
	if w.deps.NpcScript.RunNpcScript(p.Session, p, npc, "a", 5) {
		t.Error("數量視窗的回覆只給製作腳本使用")
	}
}

func TestEscortQuest(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	p.SetQuestStep(31, 2)
	other := w.player(t, 2, "乙")
	npc := w.npc(t, 71062, p.X, p.Y+1)
	sys := w.deps.NpcScript.(*NpcScriptSystem)
	if !sys.RunNpcScript(p.Session, p, npc, "start", 0) {
		t.Fatal("應開始護送")
	}
	f := w.deps.World.GetFollowerByOwner(p.CharID)
	if f == nil || !npc.Dead || npc.RespawnTimer != 0 {
		t.Fatal("NPC 應變成跟隨者並離開原位")
	}
	startEscort(w.deps, p, w.npc(t, 71075, p.X, p.Y+1), 71075)
	if w.deps.World.FollowerCount() != 1 {
		t.Fatal("一次只能帶一個人")
	}
	sys.TalkFollower(p, f)
	sys.TalkFollower(other, f)
	sys.TalkFollower(p, &world.FollowerInfo{NpcID: 1})

	if arriveEscort(w.deps, &world.FollowerInfo{NpcID: 1}, p) {
		t.Fatal("沒有護送設定的跟隨者不會抵達")
	}
	w.companionTick(escortCheckTicks)
	if p.QuestStep(31) != 2 {
		t.Fatal("還沒抵達")
	}
	w.npc(t, 71061, p.X+1, p.Y+1) // 目的地
	for p.Inv.Size() < world.MaxInventorySize {
		give(t, w.deps, p, 4, 1).Weight = 0
	}
	w.companionTick(escortCheckTicks)
	if w.deps.World.GetFollower(f.ID) == nil || f.ArriveTimer >= 0 {
		t.Fatal("背包滿時要繼續跟著，稍後再試")
	}
	p.Inv.Items = nil
	f.ArriveTimer = escortCheckTicks
	w.companionTick(1)
	if countOf(p, 40711) != 1 || p.QuestStep(31) != 3 || w.deps.World.GetFollower(f.ID) != nil {
		t.Fatalf("抵達後應得到護身符，步驟=%d", p.QuestStep(31))
	}
	if npc.RespawnTimer != escortRestTicks {
		t.Fatalf("原 NPC 稍後回到原位，計時=%d", npc.RespawnTimer)
	}
}

func TestPartyTeleportNeedsEveryClass(t *testing.T) {
	w := newFullWorld(t)
	royal, knight, elf, wizard := w.player(t, 1, "王"), w.player(t, 2, "騎"), w.player(t, 3, "妖"), w.player(t, 4, "法")
	for i, p := range []*world.PlayerInfo{royal, knight, elf, wizard} {
		resetPlayer(p, int16(i))
		p.X, p.Y = sweepX, sweepY
		p.SetQuestStep(4, 1)
	}
	npc := w.npc(t, 50043, royal.X, royal.Y+1)
	run := func() { w.deps.NpcScript.RunNpcScript(royal.Session, royal, npc, "teleport 29", 0) }

	wizard.X += 10
	run()
	if royal.MapID == 2000 || knight.MapID == 2000 {
		t.Fatal("缺一位就不能出發")
	}
	wizard.X = sweepX
	run()
	for _, p := range []*world.PlayerInfo{royal, knight, elf, wizard} {
		if p.MapID != 2000 {
			t.Fatalf("%s 沒有一起傳送", p.Name)
		}
	}
	for _, p := range []*world.PlayerInfo{royal, knight, elf, wizard} {
		w.deps.World.UpdatePosition(p.SessionID, sweepX, sweepY, sweepMap, 0)
	}
	run()
	if royal.MapID == 2000 {
		t.Fatal("15 分鐘內不能再次出發")
	}
	w.deps.NpcScript.(*NpcScriptSystem).busyUntil[50043] = time.Time{}
	run()
	if royal.MapID != 2000 {
		t.Fatal("休息結束後可以再次出發")
	}
	w.drain()
}

func TestClanTeleportBringsNearbyMembers(t *testing.T) {
	w := newFullWorld(t)
	royal, member, stranger := w.player(t, 1, "王"), w.player(t, 2, "盟"), w.player(t, 3, "外")
	run := &scriptRun{s: w.deps.NpcScript.(*NpcScriptSystem), sess: royal.Session, player: royal, npc: w.npc(t, 70779, royal.X, royal.Y+1)}
	to := &data.NpcScriptTeleport{X: 32740, Y: 32800, MapID: 217, Heading: 5, Clan: true}
	run.clanTeleport(to) // 沒有血盟時只有自己走
	if member.MapID == 217 {
		t.Fatal("沒有血盟不可帶人")
	}
	royal.ClanID, member.ClanID, stranger.ClanID = 5, 5, 6
	run.teleport(to)
	if royal.MapID != 217 || member.MapID != 217 || stranger.MapID == 217 {
		t.Fatalf("王=%d 盟=%d 外=%d", royal.MapID, member.MapID, stranger.MapID)
	}
	w.drain()
}

func TestFeedMonster(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	sys := w.deps.NpcScript.(*NpcScriptSystem)
	npc := w.npc(t, 45032, p.X, p.Y+1)
	junk := give(t, w.deps, p, 40405, 1)
	if sys.FeedNpc(p.Session, p, npc, junk, 1) || countOf(p, 40405) != 1 {
		t.Fatal("怪物不需要的道具要留在玩家身上")
	}
	mithril := give(t, w.deps, p, 40494, 60)
	sys.FeedNpc(p.Session, p, npc, mithril, 55)
	sys.FeedNpc(p.Session, p, npc, give(t, w.deps, p, 40521, 1), 99)
	if npc.Fed[3] != 1 || npc.Fed[40494] != 5 || countOf(p, 40494) != 5 {
		t.Fatalf("應做出短劍的劍身：%v", npc.Fed)
	}
	w.deps.Drops = nil
	NewItemUseSystem(w.deps).GiveDrops(p, npc)
	if countOf(p, 3) != 1 || countOf(p, 40494) != 10 || npc.Fed != nil {
		t.Fatalf("打倒後應取回成品與剩下的材料")
	}
	w.drain()
}

// TestTotemsDropOnlyForLyraQuest 圖騰只掉給接了委託、獨自打怪的玩家。
func TestTotemsDropOnlyForLyraQuest(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.player(t, 2, "乙")
	const totem = 40131
	path := filepath.Join(t.TempDir(), "drops.yaml")
	raw := "drops: [{mob_id: 45005, items: [{item_id: 40131, min: 1, max: 1, chance: 1000000}]}]"
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	if w.deps.Drops, err = data.LoadDropTable(path); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		step  int32
		hates int
		want  int32
	}{{0, 1, 0}, {1, 2, 0}, {1, 1, 1}} {
		p.Inv.Items = nil
		p.SetQuestStep(questLyra, tt.step)
		npc := w.npc(t, 45005, p.X, p.Y+1)
		npc.HateList = map[uint64]int32{}
		for i := range tt.hates {
			npc.HateList[uint64(i+1)] = 10
		}
		w.deps.ItemUse.GiveDrops(p, npc)
		if got := countOf(p, totem); got != tt.want {
			t.Errorf("步驟 %d、%d 人攻擊：得到 %d 個", tt.step, tt.hates, got)
		}
	}
	w.drain()
}
