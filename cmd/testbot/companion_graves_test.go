package main

import (
	"fmt"
	"testing"
	"time"
)

// 一小時內倒下的人次到了名額，大家就先不去；分散在好幾個小時的不算，過一陣子會再試。
func TestDeadlyPitsAreShunned(t *testing.T) {
	const pit = 41
	now := time.Now()
	for name, tt := range map[string]struct {
		apart time.Duration
		shuns bool
	}{
		"一小時內": {time.Minute, true},
		"慢慢倒下": {5 * time.Minute, false},
	} {
		var g graves
		at, told := now, 0
		for range camps[pit].room {
			at = at.Add(tt.apart)
			if g.bury(pit, camps[pit].room, at) {
				told++
			}
		}
		if g.shuns(pit, at) != tt.shuns || (told == 1) != tt.shuns {
			t.Errorf("%s：不去=%v，說了 %d 次", name, g.shuns(pit, at), told)
		}
		if g.shuns(pit+1, at) || g.shuns(pit, at.Add(graveBan)) {
			t.Errorf("%s：別的地監照去，過一陣子也要再試", name)
		}
		for range camps[pit].room { // 還在路上的人陸續倒下，不用再說一次
			if tt.shuns && g.bury(pit, camps[pit].room, at) {
				t.Errorf("%s：已經不去了還重複說", name)
			}
		}
	}
}

// 連續好幾隊都走不到的地方先不去；過很久再試，還是走不到的話一隊就夠了。
func TestUnreachablePitsAreSkipped(t *testing.T) {
	const pit = 41
	now := time.Now()
	var g graves
	for i := range strayMost {
		if told := g.lose(pit, now); told != (i == strayMost-1) || g.shuns(pit, now) != told {
			t.Fatalf("%d 隊走不到：先不去=%v，說了=%v", i+1, g.shuns(pit, now), told)
		}
	}
	if g.lose(pit, now) || g.shuns(pit+1, now) {
		t.Error("已經不去了還重複說，或連別的地方也不去")
	}
	if later := now.Add(strayBan); g.shuns(pit, later) || !g.lose(pit, later) || !g.shuns(pit, later) {
		t.Error("過一陣子要再試；一隊走不到，就知道還是不行")
	}
}

// 裡面正有人練功的地方，剛出發的隊伍走不到也照樣派人去；沒有人在裡面才算走不到。
func TestPitsWithPeopleInsideStayOpen(t *testing.T) {
	const pit = 17
	inside := func(p *post) { p.mapID, p.at = camps[pit].field.mapID, camps[pit].field.at }
	for name, tt := range map[string]struct {
		change func(p *post)
		gone   bool // 已經下線
		opens  bool
	}{
		"有人在裡面":      {inside, false, true},
		"還在路上":       {func(*post) {}, false, false},
		"路過的人不算":     {func(p *post) { inside(p); p.delving = false }, false, false},
		"別的基地的人不算":   {func(p *post) { inside(p); p.camp = pit + 1 }, false, false},
		"已經下線的人不算":   {inside, true, false},
		"在裡面的是另一張地圖": {func(p *post) { inside(p); p.mapID++ }, false, false},
	} {
		team, now := delvers(t, classElf)
		c, who := team[0].crew, team[1].charName
		c.mu.Lock()
		p := c.posts[who]
		p.camp, p.delving = pit, true
		tt.change(&p)
		c.posts[who] = p
		if tt.gone {
			delete(c.members, who)
		}
		c.mu.Unlock()
		for i := range strayMost + 1 {
			name := fmt.Sprintf("隊長%d", i)
			c.embark(name, pit)
			c.scatter(name, now)
		}
		if c.graves.shuns(pit, now) == tt.opens {
			t.Errorf("%s：先不去=%v", name, !tt.opens)
		}
		if tt.opens && c.graves.lost[pit] != 0 {
			t.Errorf("%s：有人在裡面就重新算，卻記了 %d 次", name, c.graves.lost[pit])
		}
	}
}

// 隊伍走到了沒有，不管中間換了誰當隊長都要算對；一個人先回村的不算。
func TestTeamsTellWhetherTheyArrived(t *testing.T) {
	const before = 2 // 之前已經有兩隊走不到
	inside := func(now time.Time, b *companion) {
		b.mapID, b.at = camps[b.camp].field.mapID, camps[b.camp].field.at
		b.sortie(b.band(), now)
	}
	home := func(now time.Time, b *companion) {
		b.mapID, b.at, b.rallyBy = rally.mapID, rally.at, now.Add(time.Minute)
		b.sortie(b.band(), now)
	}
	for name, tt := range map[string]struct {
		walk func(team []*companion, now time.Time)
		want int
	}{
		"走到了":        {func(team []*companion, now time.Time) { inside(now, team[0]) }, 0},
		"路上就散了":      {func(team []*companion, now time.Time) { home(now, team[0]) }, before + 1},
		"走到以後才回村":    {func(team []*companion, now time.Time) { inside(now, team[0]); home(now, team[0]) }, 0},
		"還在路上":       {func(team []*companion, now time.Time) { team[0].sortie(team[0].band(), now) }, before},
		"隊員自己先回村":    {func(team []*companion, now time.Time) { team[0].crew.release(team[1].charName); home(now, team[1]) }, before},
		"隊長先走，沒走到":   {func(team []*companion, now time.Time) { team[0].vanish(); home(now, team[0]); home(now, team[2]) }, before + 1},
		"隊長先走，還是走到了": {func(team []*companion, now time.Time) { team[0].vanish(); home(now, team[0]); inside(now, team[2]) }, 0},
		"讓別人走前面": {func(team []*companion, now time.Time) {
			team[0].lose(901)
			reports(team, now)
			team[0].march(now)
			inside(now, team[2])
		}, 0},
		"第二趟也走到了": {func(team []*companion, now time.Time) {
			captain := team[0]
			inside(now, captain)
			home(now, captain)
			for _, b := range team {
				b.mapID, b.at, b.rallyBy = rally.mapID, rally.at, time.Time{}
			}
			reports(team, now)
			captain.sortie(captain.band(), now)
			inside(now, captain)
			home(now, captain)
		}, 0},
		"走不回村裡": {func(team []*companion, now time.Time) {
			captain, late := team[0], now.Add(2*convoyWait)
			for _, b := range team {
				b.lose(902)
			}
			captain.crew.release(team[2].charName)
			captain.crew.release(team[3].charName)
			captain.passed, captain.noWay = place{captain.mapID, captain.at}, map[place]time.Time{captain.base(): late.Add(time.Hour)}
			reports(team, late)
			captain.regroup(late)
		}, before + 1},
	} {
		t.Run(name, func(t *testing.T) {
			team, now := delvers(t, classElf, classDragonKnight, classDarkElf)
			c, pit := team[0].crew, team[0].camp
			c.graves.lost = map[int]int{pit: before}
			if team[0].sortie(team[0].band(), now); !team[0].delving {
				t.Fatal("應該出發了")
			}
			for _, b := range team {
				b.at.x, b.delving = b.at.x-200, true
			}
			reports(team, now)
			tt.walk(team, now)
			if got := c.graves.lost[pit]; got != tt.want {
				t.Errorf("連續 %d 隊走不到，應該是 %d", got, tt.want)
			}
		})
	}
}

// 連續走不到的地方，下一隊就不去了。
func TestTeamsStopTryingUnreachablePits(t *testing.T) {
	team, now := delvers(t, classElf, classDragonKnight, classDarkElf)
	captain := team[0]
	for i := range strayMost {
		if captain.crew.graves.shuns(captain.camp, now) {
			t.Fatalf("才 %d 隊走不到就不去了", i)
		}
		captain.crew.embark(captain.charName, captain.camp)
		captain.crew.scatter(captain.charName, now)
	}
	if got := captain.crew.settle(captain.charName, now); got == captain.camp {
		t.Error("連續走不到，還要再去")
	}
}

// 太危險的地監不再排人；已經住在那裡的回到村裡就換地方，出征到一半的先不動。
func TestTeamsMoveOutOfDeadlyPits(t *testing.T) {
	team, now := delvers(t, classElf, classElf, classKnight)
	captain := team[0]
	c, pit := captain.crew, captain.camp
	for range camps[pit].room {
		captain.learnDeath(now)
	}
	if c.graves.shuns(pit, now) {
		t.Fatal("還沒出發，在別的地方倒下的不算")
	}
	for _, b := range team {
		b.delving = true
	}
	for range camps[pit].room {
		captain.learnDeath(now)
	}
	if !c.graves.shuns(pit, now) {
		t.Fatal("出征時倒下的要算進去")
	}
	reports(team, now)
	if got := c.settle(captain.charName, now); got != pit {
		t.Errorf("出征到一半就換到第 %d 個基地", got)
	}
	for _, b := range team {
		b.delving = false
	}
	reports(team, now)
	if got := c.settle(captain.charName, now); got == pit {
		t.Error("回到村裡還要再去太危險的地監")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	later, me := now.Add(campStay+time.Minute), c.posts[captain.charName]
	c.graves = graves{}
	delete(c.lodgings, captain.charName) // 重新找地方
	if c.pit(captain.charName, me, later) < 0 {
		t.Fatal("平常要排得到地監")
	}
	c.graves.until = map[int]time.Time{}
	for _, i := range pitOrder {
		c.graves.until[i] = later.Add(time.Hour)
	}
	if got := c.pit(captain.charName, me, later); got >= 0 {
		t.Errorf("每個地監都太危險，還排他去第 %d 個基地", got)
	}
}
