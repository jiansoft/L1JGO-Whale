package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 經驗與善惡照 Java CalcExp 依仇恨分給所有攻擊者；寵物領自己的份額，召喚獸的份額消失。
func TestNpcExpSplitByHateLikeJava(t *testing.T) {
	w := newFullWorld(t)
	w.deps.Config.Rates.ExpRate, w.deps.Config.Rates.PetExpRate, w.deps.Config.Rates.LawfulRate = 1, 1, 1
	a, b := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	for _, p := range []*world.PlayerInfo{a, b} {
		p.Level, p.Exp = 30, int32(w.deps.Scripting.ExpForLevel(30))
	}
	pet := &world.PetInfo{ID: 9301, OwnerCharID: a.CharID, Level: 1}
	w.deps.World.AddPet(pet)
	w.deps.World.AddSummon(&world.SummonInfo{ID: 9302, OwnerCharID: b.CharID})
	w.deps.World.AddPet(&world.PetInfo{ID: 9303, OwnerCharID: 777}) // 主人不在線上，不算

	npc := &world.NpcInfo{Exp: 1200, Lawful: -400}
	addCompanionHate(npc, a.CharID, pet.ID, 100)
	addCompanionHate(npc, b.CharID, 9302, 100)
	AddHate(npc, a.SessionID, 300)
	AddHate(npc, b.SessionID, 100)
	addCompanionHate(npc, 777, 9303, 50)
	aExp, bExp := a.Exp, b.Exp
	distributeNpcExp(npc, a, w.deps)
	w.drain()
	if a.Exp-aExp != 600 || b.Exp-bExp != 200 || pet.Exp != 200 {
		t.Fatalf("經驗 甲=%d 乙=%d 寵物=%d", a.Exp-aExp, b.Exp-bExp, pet.Exp)
	}
	if a.Lawful != 300 || b.Lawful != 100 {
		t.Fatalf("善惡 甲=%d 乙=%d", a.Lawful, b.Lawful)
	}

	// 沒有記到仇恨：整份給擊殺者；擊殺者也死了就沒人拿
	aExp = a.Exp
	distributeNpcExp(&world.NpcInfo{Exp: 50}, a, w.deps)
	if a.Exp-aExp != 50 {
		t.Fatalf("沒有仇恨時給擊殺者 %d", a.Exp-aExp)
	}
	a.Dead = true
	distributeNpcExp(&world.NpcInfo{Exp: 50}, a, w.deps)
	a.Dead = false
	if a.Exp-aExp != 50 {
		t.Fatal("擊殺者死亡且沒有仇恨不給經驗")
	}
}

// 隊伍：份額乘王族隊長 5.9% 與每位看得到的隊員 4%，再依等級平方分給擊殺者與看得到的隊員。
func TestNpcExpPartyShareLikeJava(t *testing.T) {
	w := newFullWorld(t)
	w.deps.Config.Rates.ExpRate, w.deps.Config.Rates.PetExpRate = 1, 1
	k, m, far, out := w.player(t, 1, "隊長"), w.player(t, 2, "隊員"), w.player(t, 3, "遠方"), w.player(t, 4, "路人")
	for _, p := range []*world.PlayerInfo{k, m, far, out} {
		p.Level, p.Exp = 40, int32(w.deps.Scripting.ExpForLevel(40))
	}
	k.ClassType = 0
	party := w.deps.World.Parties.CreateParty(k.CharID, m.CharID, 0)
	w.deps.World.Parties.AddMember(party.LeaderID, far.CharID)
	w.deps.World.Parties.AddMember(party.LeaderID, 9999) // 不在線上的隊員
	k.Known.Players[m.CharID] = world.KnownPos{}
	mPet := &world.PetInfo{ID: 9401, OwnerCharID: m.CharID, Level: 1}
	w.deps.World.AddPet(mPet)

	npc := &world.NpcInfo{Exp: 1000}
	AddHate(npc, k.SessionID, 100)
	AddHate(npc, out.SessionID, 100)
	addCompanionHate(npc, m.CharID, mPet.ID, 50)
	AddHate(npc, m.SessionID, 50)
	before := map[*world.PlayerInfo]int32{k: k.Exp, m: m.Exp, far: far.Exp, out: out.Exp}
	distributeNpcExp(npc, k, w.deps)
	w.drain()
	gain := func(p *world.PlayerInfo) int32 { return p.Exp - before[p] }
	// 總仇恨 300：路人 1000*100/300=333；隊伍份額 1000*200/300=666，乘 1.099 → 731，兩人各半 365
	// 隊員自己 50、寵物 50 → 各 182
	if gain(out) != 333 || gain(k) != 365 || gain(m) != 182 || mPet.Exp != 182 || gain(far) != 0 {
		t.Fatalf("路人=%d 隊長=%d 隊員=%d 寵物=%d 遠方=%d", gain(out), gain(k), gain(m), mPet.Exp, gain(far))
	}

	// 隊員沒出手：整份給本人
	npc = &world.NpcInfo{Exp: 1000}
	AddHate(npc, k.SessionID, 100)
	before[m], before[k] = m.Exp, k.Exp
	distributeNpcExp(npc, k, w.deps)
	if gain(m) != 549 || gain(k) != 549 {
		t.Fatalf("沒出手的隊員也分 隊長=%d 隊員=%d", gain(k), gain(m))
	}
	k.Known = nil
	distributeNpcExp(&world.NpcInfo{Exp: 10, HateList: map[uint64]int32{k.SessionID: 1}}, k, w.deps)
}

func TestExpPenaltyRateLikeJava(t *testing.T) {
	cases := map[int16]float64{1: 1, 49: 1, 50: 1, 65: 0.5, 79: 1.0 / 16, 99: 1.0 / 16777216, 120: 1.0 / 16777216}
	for level, want := range cases {
		if got := expPenaltyRate(level); got != want {
			t.Errorf("等級 %d：%v，要 %v", level, got, want)
		}
	}
}
