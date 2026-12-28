package main

import (
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 躲起來的怪物：史巴托鑽到地下、格利芬飛到空中時打不到。沒受傷的走近就會出來；
// 受了傷的要回滿血才出來，史巴托不會自己回血，所以會一直待在那一格擋路，要用無所遁形術叫出來。
// ============================================================

const (
	statusBuried = 13 // 外觀封包的動作：鑽在地下
	flyingHigh   = 2  // 外觀封包的飛行旗標：在空中

	detectionID = 13 // 無所遁形術

	lureFor    = 2 * time.Second  // 走到旁邊後等多久，還不出來就放棄
	lureAgain  = 10 * time.Minute // 放棄之後多久再試
	revealRest = 10 * time.Second // 兩次無所遁形術隔多久
	revealNear = 8                // 幾格內有鑽在地下的才放
	woundedHP  = 33               // 受傷躲起來的怪物，血都不到三分之一
)

// conceal 把叫不出來的怪物當成不能打的東西：不再是目標，走路時照樣要繞開。
func (b *companion) conceal(id int32, a actor, now time.Time) actor {
	if a.hidden && a.monster && (a.hp < 100 || now.Before(b.skip[id])) {
		a.monster = false
		if b.target == id {
			b.target = 0
		}
	}
	return a
}

// lure 在躲起來的怪物旁邊等牠出來；ok 是 false 代表等太久了，放棄。
func (b *companion) lure(id int32, now time.Time) (ok bool) {
	if b.luring != id {
		b.luring, b.lureBy = id, now.Add(lureFor)
	}
	if now.Before(b.lureBy) {
		return true
	}
	b.luring, b.skip[id] = 0, now.Add(lureAgain)
	b.actors[id] = b.conceal(id, b.actors[id], now)
	b.target = 0
	return false
}

// reveal 用無所遁形術把附近鑽在地下的怪物叫出來打掉；打不贏全部時不要叫。
func (b *companion) reveal(now time.Time) *packet.Writer {
	if b.crew.book == nil || b.target != 0 || now.Before(b.nextReveal) {
		return nil
	}
	s := b.crew.book.skills.Get(detectionID)
	if !b.knows(s) || b.mp < int32(s.MpConsume) || b.hp*10 < b.maxHP*7 {
		return nil
	}
	var group []actor
	near := false
	for _, a := range b.actors {
		if !a.buried || a.monster || a.foe == nil {
			continue
		}
		if b.avoids(a.foe, now) {
			return nil
		}
		near = near || b.at.distance(a.at) <= revealNear
		a.hp = woundedHP
		group = append(group, a)
	}
	help := 0.0
	if b.squadding() {
		help = b.squadHelp(squadSoon)
	}
	if !near || !b.survives(group, int32(float64(b.hp)*b.shared(help)), help) {
		return nil
	}
	b.nextReveal = now.Add(revealRest)
	return castSpell(detectionID, b.id, b.at)
}
