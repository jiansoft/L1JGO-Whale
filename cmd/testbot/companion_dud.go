package main

import (
	"maps"
	"sync"
	"sync/atomic"
	"time"

	"github.com/l1jgo/server/internal/data"
)

const (
	dudSwings = 200           // 大家一共打了這麼多下都沒有傷害，就是打不傷
	dudFor    = 2 * time.Hour // 這麼久之後再試一次

	actionSpell = 18 // 攻擊封包裡，放魔法的動作
)

// duds 是怎麼打都沒有傷害的怪物，例如要先喝聖水才打得傷的怨靈。牠們看起來又弱又不還手，
// 不記住的話，晚上一出現就會有幾百人圍著白打。一起打的人發現了，大家就都知道。
type duds struct {
	mu     sync.Mutex
	swings map[int32]int                       // 怪物編號 → 從上次有人打出傷害以後，大家又打了幾下
	until  atomic.Pointer[map[int32]time.Time] // 怪物編號 → 什麼時候以前都不去打；看到每一隻怪物都要查，所以不上鎖
}

// known 判斷大家是不是已經知道這種怪物打不傷。
func (d *duds) known(npcID int32, now time.Time) bool {
	m := d.until.Load()
	return m != nil && now.Before((*m)[npcID])
}

// struck 記下有人打了這種怪物一下；true 代表剛剛才確定牠打不傷。
func (d *duds) struck(npcID, damage int32, now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	known := d.known(npcID, now)
	if damage > 0 {
		delete(d.swings, npcID)
		if known { // 有人打得傷了
			d.mark(npcID, time.Time{})
		}
		return false
	}
	if known { // 還在揮最後一下的人
		return false
	}
	if d.swings == nil {
		d.swings = map[int32]int{}
	}
	d.swings[npcID]++
	if d.swings[npcID] < dudSwings {
		return false
	}
	delete(d.swings, npcID)
	d.mark(npcID, now.Add(dudFor))
	return true
}

// mark 換上一份新的名單，正在看舊名單的人不受影響。要先鎖住 mu。
func (d *duds) mark(npcID int32, until time.Time) {
	next := map[int32]time.Time{}
	if old := d.until.Load(); old != nil {
		maps.Copy(next, *old)
	}
	next[npcID] = until
	d.until.Store(&next)
}

// avoids 判斷是不是不該去惹這種怪物：剛被牠打倒過，或怎麼打都沒有傷害。
func (b *companion) avoids(t *data.NpcTemplate, now time.Time) bool {
	return b.afraid(t) || b.crew.duds.known(t.NpcID, now)
}
