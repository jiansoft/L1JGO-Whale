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

	menaceRoom = 9 // 離一次就能打倒自己的怪物至少這麼遠，牠們的魔法大約打得到 6 格
)

// tyrant 判斷是不是絕對打不贏的頭目。牠們的範圍魔法一次就能打倒一整群人，沒有打到自己也要先讓開。
func (b *companion) tyrant(t *data.NpcTemplate) bool {
	return t != nil && t.HP >= bossHP && int(t.Level) >= int(b.level)+bossGap
}

// menace 是看到就該讓開的怪物，room 是要離多遠。
type menace struct {
	actor
	room int32
}

// menaces 是畫面內該讓開的怪物：打不贏的頭目，以及會主動攻擊、一次魔法就能打倒自己的怪物。
func (b *companion) menaces() []menace {
	var found []menace
	for _, a := range b.actors {
		switch {
		case !a.monster || a.foe == nil:
		case b.tyrant(a.foe):
			found = append(found, menace{a, bossRoom})
		case a.foe.Agro && b.jolt(a.foe)*unlucky >= float64(b.maxHP):
			found = append(found, menace{a, menaceRoom})
		}
	}
	return found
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
	threats := b.menaces()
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
		b.trip, b.nextShop = journey{}, now.Add(dangerFor/2)
	}
	b.fledWhy, b.fledAt = fmt.Sprintf("剛剛看到%s 那個打不贏 要離遠一點", near.foe.Name), now
	if b.crew.claim("flee", 1, now) {
		b.say(0, pick(linesFlee))
	}
	if (len(b.attackers(now)) > 0 || b.hp*2 < b.maxHP) && now.After(b.nextVanish) {
		if pkt := b.vanish(); pkt != nil {
			b.nextVanish = now.Add(10 * time.Second)
			return pkt, 2 * time.Second, true
		}
	}
	if away, found := b.refuge(now); found {
		return b.walk(away, 0)
	}
	return nil, 0, false
}
