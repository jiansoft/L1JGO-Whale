package main

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// 每個人隔一段時間重抽要不要自己練：比例要對，同一段時間裡不變，也不會大家同時重抽。
func TestLonersAreDrawnByTurns(t *testing.T) {
	c, now := &crew{}, time.Unix(1_800_000_000, 0)
	if c.loner("隊長", now) {
		t.Error("沒有設定時，大家都編隊")
	}
	for _, share := range []int{30, 50, 100} {
		c.cfg.lone = share
		const people = 4000
		alone := 0
		var switched [12]int // 接下來每一小時有幾個人改變
		var atOnce [60]int   // 接下來每一分鐘有幾個人改變
		for i := range people {
			name := fmt.Sprintf("機器人%d", i)
			if c.loner(name, now) {
				alone++
			}
			for h := range switched {
				if at := now.Add(time.Duration(h) * loneFor); c.loner(name, at) != c.loner(name, at.Add(loneFor)) {
					switched[h]++
				}
			}
			for m := range atOnce {
				if at := now.Add(time.Duration(m) * time.Minute); c.loner(name, at) != c.loner(name, at.Add(time.Minute)) {
					atOnce[m]++
				}
			}
		}
		if want := people * share / 100; alone < want*9/10 || alone > want*11/10 {
			t.Errorf("每一百人要有 %d 個自己練，%d 人裡卻有 %d 個", share, people, alone)
		}
		if n := slices.Max(atOnce[:]); n > people/20 {
			t.Errorf("大家要錯開來重抽，一分鐘裡卻有 %d 個人改變", n)
		}
		if share == 50 && (slices.Min(switched[:]) < people*42/100 || slices.Max(switched[:]) > people*58/100) {
			t.Errorf("每小時重抽和上一次無關，大約一半的人會改變：%v", switched)
		}
	}
}

// 輪到自己練的人不跟隊長，原本跟著他的人去找別人；去地下時還是整隊去。
func TestLonersLeaveTheirSquad(t *testing.T) {
	captain, archer := squadOf(t)
	c, now := captain.crew, time.Now()
	step := func() {
		captain.report(now)
		archer.report(now)
		for _, b := range []*companion{captain, archer} {
			b.nextEnlist = time.Time{}
			b.march(now)
		}
	}
	step()
	if archer.captain != "隊長" {
		t.Fatalf("前提是妖精跟著騎士，隊長卻是 %q", archer.captain)
	}
	c.cfg.lone = 100
	step()
	if archer.captain != "" || captain.teamed() || archer.teamed() {
		t.Errorf("都輪到自己練，還有人在一起：%q %v", archer.captain, c.bands)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	lead := c.posts["隊長"]
	if !lead.lone || !lead.solo() || lead.squadRoom() != 0 {
		t.Error("自己練的人不收隊員")
	}
	for i := range camps {
		if lead.camp = i; camps[i].deep() == lead.solo() {
			t.Errorf("第 %d 個基地（出征 %v）：自己練 %v", i, camps[i].deep(), lead.solo())
		}
	}
	lead.camp, lead.lone = 0, false
	c.posts["隊長"], c.squads = lead, nil
	follower := c.posts["隊員"]
	follower.lone = false
	c.posts["隊員"] = follower
	c.follow("隊員", "隊長", now)
	lead.lone = true
	c.posts["隊長"] = lead
	c.mu.Unlock()
	c.enlist("隊長", now)
	c.mu.Lock()
	if len(c.bands["隊長"]) != 0 {
		t.Error("隊長要自己練了，跟著他的人去找別的隊伍")
	}
}

func TestLoneShareIsChecked(t *testing.T) {
	cfg := companionConfig{owner: "主人", password: "x", bots: 1}
	for share, ok := range map[int]bool{-1: false, 0: true, 100: true, 101: false} {
		cfg.lone = share
		if err := cfg.validate(true); (err == nil) != ok {
			t.Errorf("-lone %d：%v", share, err)
		}
	}
}
