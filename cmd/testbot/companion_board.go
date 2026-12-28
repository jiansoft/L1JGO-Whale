package main

import (
	"iter"
	"maps"
	"slices"
	"sync"
	"time"
)

// ============================================================
// 近況快照 — 幾千個機器人一起想事情時，不用互相等
//
// 每次思考都要看好幾次隊友的近況。要是每次都拿著 crew.mu 把全部人看過一遍，
// 幾千個時大家都在排隊等這把鎖，連收封包都會慢下來。
// 人多時改看快照：四分之一秒畫一份新的，做好以後就不再改，看的時候不用上鎖。
// ============================================================

const (
	boardFrom = 300                    // 超過幾個人才用快照；人少時直接看最新的
	boardFor  = 250 * time.Millisecond // 一份用多久
	boardCell = 32                     // 一區的邊長
)

// board 是某一刻大家的近況。
type board struct {
	when    time.Time
	posts   map[string]*poster
	cells   map[boardKey][]*poster // 照位置分區
	clans   map[string][]*poster   // 照血盟分
	squads  map[string]member      // 隊員 → 隊長
	bands   map[string][]string    // 隊長 → 隊員
	census  map[int]census         // 每一區最近有幾隻怪物
	busy    map[int]int            // 每一區有幾個人要去
	dangers []danger
	alms    map[string]alms
	kited   float64
	room    room
	spoken  time.Time // 主人最近一次說話

	ownerID            int32
	ownerAt, toldAt    place
	ownerSeen, toldBy  time.Time
	harvests, feats    map[place]harvest
	common, mentorOnly func() func(at place, estimate float64) float64 // 見 proven
	all                func() map[string]post                          // 見 roll
	pledge             func() *pledge                                  // 見 pledges

	mu     sync.Mutex
	buyers map[int]purchase // 基地 → 輪到誰買魔法袋
}

type boardKey struct {
	mapID  int16
	cx, cy int32
}

type poster struct {
	name string
	post
}

type purchase struct {
	name  string
	buyer post
	lack  int32
}

// glimpse 是最近的一份快照；人少時是 nil，直接看最新的就好。
func (c *crew) glimpse() *board {
	bd := c.board.Load()
	if bd == nil || time.Since(bd.when) < boardFor {
		return bd
	}
	c.redraw()
	return c.board.Load()
}

// redraw 重畫快照；別人正在畫的時候不等他，先看舊的。
func (c *crew) redraw() {
	if !c.drawing.CompareAndSwap(false, true) {
		return
	}
	defer c.drawing.Store(false)
	if bd := c.board.Load(); bd == nil || time.Since(bd.when) >= boardFor {
		c.board.Store(c.sketch(time.Now()))
	}
}

// sketch 畫一份快照；人少時是 nil。拿著鎖的時候只抄資料，分類等放開以後再做。
func (c *crew) sketch(now time.Time) *board {
	c.mu.Lock()
	if len(c.posts) <= boardFrom {
		c.mu.Unlock()
		return nil
	}
	all := make([]poster, 0, len(c.posts))
	for name, p := range c.present() {
		all = append(all, poster{name, p})
	}
	c.dangers = slices.DeleteFunc(c.dangers, func(d danger) bool { return now.After(d.until) })
	bd := &board{
		when: now, squads: maps.Clone(c.squads), census: maps.Clone(c.census), dangers: slices.Clone(c.dangers), alms: maps.Clone(c.alms),
		kited: c.kited.share(), room: c.room, ownerID: c.ownerID, ownerAt: c.ownerAt, ownerSeen: c.ownerSeen, toldAt: c.toldAt, toldBy: c.toldBy,
		harvests: maps.Clone(c.harvests), feats: maps.Clone(c.feats),
	}
	if n := len(c.spoken); n > 0 {
		bd.spoken = c.spoken[n-1].at
	}
	size := c.roster()
	room := c.clanRoom(len(size))
	c.mu.Unlock()

	bd.posts, bd.cells, bd.bands = make(map[string]*poster, len(all)), map[boardKey][]*poster{}, map[string][]string{}
	bd.busy, bd.buyers, bd.clans = map[int]int{}, map[int]purchase{}, map[string][]*poster{}
	for i := range all {
		p := &all[i]
		bd.posts[p.name] = p
		k := boardKey{p.mapID, p.at.x / boardCell, p.at.y / boardCell}
		bd.cells[k] = append(bd.cells[k], p)
		bd.clans[p.clan] = append(bd.clans[p.clan], p)
		if p.bound(now) {
			bd.busy[p.hunting]++
		}
	}
	for who, m := range bd.squads {
		bd.bands[m.captain] = append(bd.bands[m.captain], who)
	}
	bd.common = sync.OnceValue(func() func(place, float64) float64 { return trusting(bd.harvests) })
	bd.mentorOnly = sync.OnceValue(func() func(place, float64) float64 { return trusting(bd.feats) })
	bd.pledge = sync.OnceValue(func() *pledge { return canvass(bd.everyone(), size, room, now) })
	bd.all = sync.OnceValue(func() map[string]post { return maps.Collect(bd.everyone()) })
	return bd
}

// bound 判斷是不是正要去某一區練功。
func (p post) bound(now time.Time) bool { return p.hunting >= 0 && now.Sub(p.when) < regrow }

// present 是還在線上的每個人的近況。呼叫端要持有 mu。
func (c *crew) present() iter.Seq2[string, post] {
	return func(yield func(string, post) bool) {
		for name, p := range c.posts {
			if c.members[name] != nil && !yield(name, p) {
				return
			}
		}
	}
}

func (bd *board) everyone() iter.Seq2[string, post] {
	return func(yield func(string, post) bool) {
		for name, p := range bd.posts {
			if !yield(name, p.post) {
				return
			}
		}
	}
}

// mates 是同一張地圖、reach 格內的其他機器人。只要看一遍時用 nearby，不用每次都抄一份。
func (b *companion) mates(reach int32) map[string]post {
	near := map[string]post{}
	for name, p := range b.nearby(reach) {
		near[name] = *p
	}
	return near
}

// mate 是同一張地圖、reach 格內叫 name 的機器人；不在旁邊時是 nil。不要修改內容。
func (b *companion) mate(name string, reach int32) *post {
	var p *post
	if bd := b.crew.glimpse(); bd == nil {
		if latest, ok := b.crew.post(name); ok && b.crew.member(name) != nil {
			p = &latest
		}
	} else if mate := bd.posts[name]; mate != nil {
		p = &mate.post
	}
	if p == nil || name == b.charName || p.mapID != b.mapID || b.at.distance(p.at) > reach {
		return nil
	}
	return p
}

// nearby 依序是同一張地圖、reach 格內的其他機器人。不要修改內容。
func (b *companion) nearby(reach int32) iter.Seq2[string, *post] {
	return func(yield func(string, *post) bool) {
		for name, p := range b.crew.around(place{b.mapID, b.at}, reach) {
			if name != b.charName && !yield(name, p) {
				return
			}
		}
	}
}

// around 依序是離 at 這個地方 reach 格內的機器人。
func (c *crew) around(at place, reach int32) iter.Seq2[string, *post] {
	bd := c.glimpse()
	if bd == nil {
		near := map[string]*post{} // 先抄好再放開鎖，看的人才能做別的事
		c.mu.Lock()
		for name, p := range c.present() {
			if p.mapID == at.mapID && at.at.distance(p.at) <= reach {
				near[name] = &p
			}
		}
		c.mu.Unlock()
		return maps.All(near)
	}
	return func(yield func(string, *post) bool) { bd.around(at, reach, yield) }
}

func (bd *board) around(at place, reach int32, yield func(string, *post) bool) {
	for cx := (at.at.x - reach) / boardCell; cx <= (at.at.x+reach)/boardCell; cx++ {
		for cy := (at.at.y - reach) / boardCell; cy <= (at.at.y+reach)/boardCell; cy++ {
			for _, p := range bd.cells[boardKey{at.mapID, cx, cy}] {
				if at.at.distance(p.at) <= reach && !yield(p.name, &p.post) {
					return
				}
			}
		}
	}
}

// team 是 name 那一隊的人，隊長在第一個；members 裡沒有隊員時只有隊長自己。
func (bd *board) team(name string) (captain string, members []string) {
	captain = name
	if m, follows := bd.squads[name]; follows {
		captain = m.captain
	}
	return captain, bd.bands[captain]
}
