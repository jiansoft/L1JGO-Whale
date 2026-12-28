package main

import (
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
			if g.bury(pit, at) {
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
			if tt.shuns && g.bury(pit, at) {
				t.Errorf("%s：已經不去了還重複說", name)
			}
		}
	}
}

// 太危險的地監不再排人；已經住在那裡的回到村裡就換地方，出征到一半的先不動。
func TestTeamsMoveOutOfDeadlyPits(t *testing.T) {
	team, now := delvers(t, classElf, classElf, classKnight)
	captain := team[0]
	c, pit := captain.crew, captain.camp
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
