package main

import (
	"testing"
	"time"
)

// 隊長在找怪時，隊員就近打自己應付得來的；有人需要幫忙時才放下。
func TestFollowersForage(t *testing.T) {
	const preyID, orcID = mobID + 1, 97001 // 妖魔，一下就打倒
	setup := func(t *testing.T) (captain, archer *companion, now time.Time) {
		captain, archer = squadOf(t)
		archer.level, archer.hp, archer.maxHP = 18, 300, 300
		now = time.Now()
		captain.report(now)
		archer.report(now)
		archer.march(now)
		archer.wild(t, preyID, orcID, point{archer.at.x + 3, archer.at.y})
		return captain, archer, now
	}

	t.Run("隊長沒有目標", func(t *testing.T) {
		captain, archer, now := setup(t)
		if id, ok := archer.forage(now); !ok || id != preyID {
			t.Fatalf("應該自己去打身邊的妖魔，卻是 %d", id)
		}
		archer.engage(preyID, false)
		archer.report(now)
		if p := captain.crew.posts["隊員"]; !p.alone || captain.squadHelp(squadSoon) <= 0 {
			t.Errorf("要讓隊長知道手上有事：%v", p.alone)
		}
		captain.wild(t, preyID, orcID, archer.actors[preyID].at)
		if !captain.covered(preyID) {
			t.Error("隊員自己挑的怪物，不用別人過去")
		}
		captain.crew.posts["隊員"] = post{mapID: archer.mapID, at: archer.at, hp: 40, target: preyID, alone: true, hunted: true, level: 20, when: now}
		if captain.covered(preyID) {
			t.Error("血剩不多時要過去幫忙")
		}
	})

	for name, change := range map[string]func(captain, archer *companion, now time.Time){
		"血不夠":   func(_, archer *companion, _ time.Time) { archer.hp = 150 },
		"隊長在趕路": func(captain, _ *companion, _ time.Time) { captain.trip = journey{why: whyHunt, far: true} },
		"要回村集合": func(captain, _ *companion, now time.Time) { captain.rallyBy = now.Add(time.Minute) },
		"離隊長太遠": func(captain, archer *companion, _ time.Time) { // 怪物在兩個人中間
			captain.at.x = archer.at.x + squadSoon + 1
			archer.wild(t, preyID, orcID, point{captain.at.x - forageNear + 1, archer.at.y})
		},
		"怪物離隊長太遠": func(captain, archer *companion, _ time.Time) {
			captain.at.x = archer.actors[preyID].at.x - forageNear - 1
		},
		"怪物太強": func(_, archer *companion, _ time.Time) { archer.wild(t, preyID, wolfID, archer.actors[preyID].at) },
	} {
		t.Run(name, func(t *testing.T) {
			captain, archer, now := setup(t)
			change(captain, archer, now)
			captain.report(now)
			if id, ok := archer.forage(now); ok {
				t.Errorf("不該自己去打 %d", id)
			}
		})
	}

	t.Run("只挑輕鬆打得完的", func(t *testing.T) {
		captain, archer, now := setup(t)
		if _, ok := archer.preyWhere(captain.at, forageNear, func([]actor) bool { return false }, now); ok {
			t.Error("不適合的不該選")
		}
		if !archer.handy(archer.gang(preyID, now)) {
			t.Error("妖魔一下就打倒，應該自己去打")
		}
		archer.wild(t, mobID, wolfID, archer.at)
		if archer.handy(archer.gang(mobID, now)) {
			t.Error("狼人打起來很痛，不該自己去打")
		}
		captain.wild(t, mobID, wolfID, archer.at)
		p := captain.crew.posts["隊員"]
		p.target, p.hp, p.level = mobID, 100, 1
		captain.crew.posts["隊員"] = p
		if captain.covered(mobID) {
			t.Error("隊員還要打很久，應該過去幫忙")
		}
		p.alone = true
		captain.crew.posts["隊員"] = p
		if !captain.covered(mobID) {
			t.Error("隊員自己挑的，不用過去")
		}
	})

	t.Run("隊長需要幫忙", func(t *testing.T) {
		captain, archer, now := setup(t)
		foe := point{captain.at.x - 1, captain.at.y}
		captain.wild(t, mobID, wolfID, foe)
		archer.wild(t, mobID, wolfID, foe)
		captain.engage(mobID, false)
		captain.report(now)
		captain.crew.posts["隊長"] = func(p post) post { p.hp, p.hunted = 50, true; return p }(captain.crew.posts["隊長"])
		if id, _ := archer.nextFoe(now); id != mobID {
			t.Errorf("隊長血不多，應該先去幫他，卻去打 %d", id)
		}
		p := captain.crew.posts["隊長"]
		p.hp, p.level = 100, 60 // 一下就打倒了
		captain.crew.posts["隊長"] = p
		if id, ok := archer.nextFoe(now); ok {
			t.Errorf("隊長自己馬上打完，不用放下手邊的事去打 %d", id)
		}
		if id, _ := archer.forage(now); id != preyID {
			t.Errorf("隊長自己馬上打完，應該去打別隻，卻去打 %d", id)
		}
		delete(archer.actors, preyID)
		if id, _ := archer.forage(now); id != mobID {
			t.Errorf("附近沒有別的怪物，還是去幫忙，卻去打 %d", id)
		}
	})
}

// 補給與休息排在分頭打怪前面，不會因為身邊一直有怪就不去喝水買東西。
func TestForageAfterRest(t *testing.T) {
	captain, archer := squadOf(t)
	archer.level, archer.hp, archer.maxHP = 18, 300, 300
	now := time.Now()
	captain.report(now)
	archer.report(now)
	archer.march(now)
	archer.wild(t, mobID+1, 97001, point{archer.at.x + 3, archer.at.y})
	archer.nextGift = now.Add(time.Hour) // 新手裝備領過了
	archer.restUntil, archer.hp = now.Add(time.Minute), 220
	if !archer.resting(now) {
		t.Fatal("應該在休息")
	}
	if archer.roam(now); archer.target != 0 {
		t.Error("還在休息，不該去打怪")
	}
	archer.restUntil, archer.hp = time.Time{}, 300
	archer.roam(now)
	if archer.target != mobID+1 || archer.ownPrey != mobID+1 {
		t.Errorf("休息夠了應該去打身邊的妖魔，卻是 %d", archer.target)
	}
}

// 隊長在找怪時，隊員看到打得贏的就叫大家一起打；已經有人在打時不再叫一隻。
func TestFollowerCallsForHelp(t *testing.T) {
	captain, archer := squadOf(t)
	archer.level, archer.hp, archer.maxHP = 16, 300, 300
	archer.give(t, 903, healPotionID, 200, " (200)")
	archer.give(t, 904, adenaID, 90000, "") // 補血不用等
	now := time.Now()
	captain.trip = journey{why: whyHunt, bound: point{captain.at.x + 40, captain.at.y}}
	captain.report(now)
	archer.report(now)
	archer.march(now)
	wolf := point{archer.at.x + 6, archer.at.y}
	archer.wild(t, mobID, wolfID, wolf)
	captain.wild(t, mobID, wolfID, wolf)

	if !captain.seeking() {
		t.Fatal("隊長正在附近找怪")
	}
	captain.crew.posts["隊長"] = func(p post) post { p.target = 5; return p }(captain.crew.posts["隊長"])
	if id, ok := archer.forage(now); ok {
		t.Errorf("隊長已經在打了，不該再叫大家去打 %d", id)
	}
	captain.report(now)
	archer.nextForage = time.Time{}
	id, ok := archer.forage(now)
	if !ok || id != mobID {
		t.Fatalf("一個人打不完的狼人，應該叫大家一起打：%d", id)
	}
	archer.engage(id, false)
	archer.report(now)
	if p := captain.crew.posts["隊員"]; !p.calls || p.alone {
		t.Errorf("要讓大家知道需要幫忙：叫人 %v、自己打 %v", p.calls, p.alone)
	}
	if id, ok := captain.nextFoe(now); !ok || id != mobID {
		t.Errorf("隊長應該過去一起打，卻去打 %d", id)
	}
}
