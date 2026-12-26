package main

import (
	"fmt"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

const (
	bossGap  = 25   // 等級高自己這麼多的頭目，再多人也打不贏
	bossHP   = 5000 // 血這麼多才算頭目，一般怪物交給平常的勝算判斷
	bossRoom = 16   // 離頭目至少這麼遠；火焰放射一類的範圍魔法打得到 10 格
	bossLair = 25   // 看過頭目的地方幾格內先不去

	menaceRoom = 9 // 離魔法很痛的怪物至少這麼遠，牠們的魔法大約打得到 6 格

	wrathFor = 30 * time.Second // 不會主動打人的頭目，動過手之後多久內還是離遠一點

	corneredFor = 4 * time.Minute // 這麼久沒有經驗、又一直看到頭目，就是被牠擋住去路了
)

// tyrant 判斷是不是絕對打不贏的頭目。牠們的範圍魔法一次就能打倒一整群人，沒有打到自己也要先讓開。
func (b *companion) tyrant(t *data.NpcTemplate) bool {
	return t != nil && t.HP >= bossHP && int(t.Level) >= int(b.level)+bossGap
}

// wipes 判斷這種怪物會不會一次範圍魔法就打倒隊友。自己撐得住也要讓開，例如帶隊的人遇到變形怪首領。
func (b *companion) wipes(t *data.NpcTemplate) bool {
	return t.Agro && b.squadding() && b.frail > 0 && b.scorch(t)*unlucky >= float64(b.frail)
}

// menace 是看到就該讓開的怪物，room 是要離多遠。
type menace struct {
	actor
	room int32
	calm bool // 沒有人惹牠就不會動手：可以從旁邊經過，但不要在附近打怪，牠會幫同族
}

// provokes 判斷這種怪物會不會看到自己就打過來；有的頭目只打某幾種職業。
func (b *companion) provokes(t *data.NpcTemplate) bool {
	return t.Agro || slices.Contains(t.AgroGfx, int32(b.class))
}

// menaces 是畫面內該讓開的怪物：打不贏的頭目，以及會主動攻擊、一兩次魔法就能打倒自己的怪物。
func (b *companion) menaces(now time.Time) []menace {
	var found []menace
	for _, a := range b.actors {
		switch {
		case !a.monster || a.foe == nil:
		case b.wipes(a.foe):
			found = append(found, menace{a, bossRoom, false})
		case b.tyrant(a.foe):
			found = append(found, menace{a, bossRoom, !b.provokes(a.foe) && now.Sub(a.roused) > wrathFor})
		case b.deadly(a.foe):
			found = append(found, menace{a, menaceRoom, false})
		}
	}
	return found
}

// cornered 判斷是不是被頭目擋住去路，一直躲也出不去。
func (b *companion) cornered(now time.Time) bool {
	last := b.earnedAt
	if last.Before(b.expSince) { // 上線以後還沒有打到東西
		last = b.expSince
	}
	return b.growing() && !last.IsZero() && now.Sub(last) > corneredFor
}

// menaced 判斷 at 是不是在 threats 其中一隻的附近。
func menaced(threats []menace, at point) bool {
	return slices.ContainsFunc(threats, func(m menace) bool { return m.at.distance(at) <= m.room })
}

// shun 看到打不贏的頭目就通知大家，離該讓開的怪物太近時離開；ok 是 false 代表不用躲。
// 跟著主人或奉命留守時不躲，不可以丟下主人。
func (b *companion) shun(now time.Time) (*packet.Writer, time.Duration, bool) {
	if b.mode != modeFree && !b.offDuty {
		return nil, 0, false
	}
	threats := slices.DeleteFunc(b.menaces(now), func(m menace) bool { return m.calm })
	for _, a := range threats {
		if a.room != bossRoom {
			continue
		}
		b.crew.warnOf(danger{
			mapID: b.mapID, at: a.at, until: now.Add(dangerFor),
			level: byte(int(a.foe.Level) - bossGap - fearLevels), boss: a.foe.NpcID,
		})
	}
	i := slices.IndexFunc(threats, func(a menace) bool { return a.at.distance(b.at) <= a.room })
	if i < 0 {
		return nil, 0, false
	}
	near := threats[i]
	if b.target != 0 {
		b.skip[b.target] = now.Add(time.Minute)
		b.target = 0
	}
	if near.room == bossRoom && b.trip.mapID == b.mapID && b.trip.at.distance(near.at) <= bossLair { // 要去的地方就在頭目旁邊
		if b.store.shop != nil { // 不清掉的話，會一直往那家店走、看到頭目又跑開
			b.noWay[b.store.place], b.store = now.Add(dangerFor/2), merchant{}
		}
		b.trip, b.nextShop = journey{}, now.Add(dangerFor/2)
	}
	b.fledWhy, b.fledAt = fmt.Sprintf("剛剛看到%s 那個打不贏 要離遠一點", near.foe.Name), now
	if b.crew.claim("flee", 1, now) {
		b.say(0, pick(linesFlee))
	}
	trapped := near.room == bossRoom && b.cornered(now)
	if (len(b.attackers(now)) > 0 || b.hp*2 < b.maxHP || trapped) && now.After(b.nextVanish) {
		if pkt := b.vanish(); pkt != nil {
			b.nextVanish = now.Add(10 * time.Second)
			return pkt, 2 * time.Second, true
		}
	}
	if trapped && b.level < sailLevel { // 倒下也不扣經驗，直接走過去
		return nil, 0, false
	}
	if away, found := b.refuge(now); found {
		return b.walk(away, 0)
	}
	return nil, 0, false
}
