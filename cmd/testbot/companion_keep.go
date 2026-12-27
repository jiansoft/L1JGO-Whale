package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 守城：城主先向守衛問下次攻城的時間。開戰時城門會關上，外面的人進不去，所以大家要提早帶夠水進城，
// 一部分人守在城門裡面，其他人守塔。金庫的錢由盟員照需要領：先買守城的水，再買裝備，裝備夠好才強化。
// ============================================================

const (
	guardEarly = 25 * time.Minute // 開戰前多久進城
	stockEarly = 3 * time.Hour    // 開戰前多久開始多帶水
	lateStart  = 2 * time.Minute  // 過了時間還沒開戰，當作時間改了
	lastAudit  = 75 * time.Minute // 開戰前多久再去領一次錢；攻城開始時金庫會歸零

	siegeLow  = 40 // 快開戰時，水少於幾瓶就去買
	siegeFull = 120

	keepPart = 13 // 有城的血盟，盟員一次最多領倉庫的幾分之一；滿編 26 人，大約輪兩圈領完
	keepRest = 30 * time.Minute

	gateNear, gateFar = 2, 7 // 守城門的人站在門後面幾格
	gateFarther       = 18   // 站不下時最多找到幾格外
	gateLeast         = 17   // 滿編的血盟有這麼多人守門
	gatePosts         = 40
	chasePad          = 10 // 追人時只在附近這幾格內找路
	repelTries        = 2

	inquireRest = 2 * time.Minute
	whyInquire  = "去問攻城時間"

	dwarfKeep = 6 // 血盟傳送卷軸送到侏儒城裡一間鎖著的房間，開戰後走不到塔
)

// realm 是一個血盟的城堡。
type realm struct {
	castle int32 // 0 代表沒有城堡
	on     bool  // 正在攻城
	next   time.Time
}

// nears 判斷是不是再過 within 就要開戰了；已經開戰的不算。
func (r realm) nears(now time.Time, within time.Duration) bool {
	return r.castle != 0 && !r.on && !r.next.IsZero() && now.After(r.next.Add(-within)) && now.Before(r.next.Add(lateStart))
}

// realm 是 clan 的城堡。每個人每一步都會問，所以不鎖。
func (w *warroom) realm(clan string) realm {
	if all := w.realms.Load(); all != nil {
		return (*all)[clan]
	}
	return realm{}
}

func (b *companion) realm() realm { return b.crew.war.realm(b.clan) }

// mustering 判斷是不是該提早進城準備守城了。
func (b *companion) mustering(now time.Time) bool { return b.realm().nears(now, guardEarly) }

// bracing 判斷是不是要多帶水：自己的城快開戰了，或正在打。
func (b *companion) bracing(now time.Time) bool {
	r := b.realm()
	return r.castle != 0 && r.on || r.nears(now, stockEarly)
}

// endowed 判斷自己的血盟有沒有城堡的稅金可以花。
func (b *companion) endowed() bool { return b.realm().castle != 0 }

// shortfall 是還差多少錢：先算守城的水，再算正在存錢買的裝備或卷軸。
func (b *companion) shortfall() int32 {
	need := int64(max(min(siegeFull-b.potions(), b.canCarry()), 0)) * bottleGold
	if b.desire.item != 0 {
		need += withTax(b.desire.price) + pocketMoney
	}
	return int32(max(need-int64(b.count(adenaID)), 0))
}

// recalls 判斷用血盟傳送卷軸回城是不是比走過去好。
func (b *companion) recalls(hold *stronghold, now time.Time) bool {
	return hold.id != dwarfKeep && b.count(clanScrollID) > 0 && now.After(b.nextVanish) && b.mayEscape() &&
		b.mapID != hold.inner && (b.mapID != hold.mapID || b.at.distance(hold.muster) > 2*keepStroll)
}

// ---------- 守城門 ----------

// stations 找出守每一道城門時站的地方：門的裡面、離門幾格以內，中間留一條路給晚到的人走。
// 門後面是窄路時站不下，就往裡面多找幾格，守在路口。
func (h *handbook) stations(hold *stronghold, maps *data.MapDataTable, from point, way []byte) {
	trail := []point{from}
	for _, heading := range way {
		trail = append(trail, trail[len(trail)-1].step(heading))
	}
	for _, gate := range hold.gates {
		var posts []point
		for i, start := range trail {
			if i == 0 || !gate.parts(trail[i-1], start) {
				continue
			}
			for far := int32(gateFar); far <= gateFarther && len(posts) < gateLeast; far += gateFar / 2 {
				posts = h.behind(hold, maps, gate, start, far, trail)
			}
			break
		}
		hold.posts = append(hold.posts, posts[:min(len(posts), gatePosts)])
	}
}

// behind 是從 start 走得到、離門 far 格以內、不擋在 trail 上的格子，離門近的在前面。
func (h *handbook) behind(hold *stronghold, maps *data.MapDataTable, gate *bulwark, start point, far int32, trail []point) (posts []point) {
	seen, queue := map[point]bool{start: true}, []point{start}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		if gate.at.distance(at) >= gateNear && !slices.ContainsFunc(trail, func(p point) bool { return p.distance(at) <= 1 }) {
			posts = append(posts, at)
		}
		for heading := range byte(8) {
			to := at.step(heading)
			if seen[to] || gate.at.distance(to) > far || h.portals[hold.mapID][to] || h.cracks[hold.mapID][to] ||
				!maps.IsPassableIgnoreOccupant(hold.mapID, at.x, at.y, int(heading)) ||
				slices.ContainsFunc(h.seams[hold.mapID][at], func(w *bulwark) bool { return w.parts(at, to) }) {
				continue
			}
			seen[to] = true
			queue = append(queue, to)
		}
	}
	slices.SortFunc(posts, func(p, q point) int {
		return cmp.Or(cmp.Compare(gate.at.distance(p), gate.at.distance(q)), cmp.Compare(p.x, q.x), cmp.Compare(p.y, q.y))
	})
	return posts
}

// gatePost 是守城門的人要站的那一格；守塔的人、盟主，或城門都破了時 ok 是 false。
// 三個人裡有兩個守最外面那道還沒破的門，破了就退到下一道，最後退到塔邊。
func (b *companion) gatePost(hold *stronghold, on bool) (spot point, ok bool) {
	if b.rank%3 == 0 || b.lord == b.charName {
		return point{}, false
	}
	i := 0
	if on { // 還沒開戰時門是開著的，先去第一道等
		i = slices.IndexFunc(hold.gates, func(w *bulwark) bool { return !w.open.Load() })
	}
	if i < 0 || i >= len(hold.posts) || len(hold.posts[i]) == 0 {
		return point{}, false
	}
	return hold.posts[i][b.rank*2/3%len(hold.posts[i])], true
}

// ---------- 問攻城時間 ----------

// keepGuards 是每座城可以問攻城時間的守衛，guardPages 是他們回答的那一頁。
var (
	keepGuards = map[int32][]int32{1: {60514}, 2: {60560}, 3: {60552}, 4: {60524, 60525, 60529}, 5: {70857}, 6: {60530, 60531}, 7: {60533, 60534}, 8: {81156}}
	guardPages = map[string]int32{"ktguard7": 1, "orcguard7": 2, "wdguard7": 3, "grguard7": 4, "heguard7": 5, "dcguard7": 6, "adguard7": 7, "dfguard3": 8}
)

// inquiry 是城主問攻城時間的狀態。
type inquiry struct {
	nextInquiry time.Time
	inquiredAt  time.Time
}

// inquire 讓城主走去自己城堡的守衛旁邊，問下次什麼時候攻城；ok 是 false 代表不用問，或去不了。
func (b *companion) inquire(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if r := b.realm(); b.keep == 0 || r.castle != b.keep || r.next.After(now) || b.levy > 0 || now.Before(b.nextInquiry) || b.crew.war.raging.Load() ||
		slices.Contains(deepWilds, b.mapID) && b.potions() <= potionsLow { // 在危險的地方沒水了，先去買水再辦事
		b.inquiredAt = time.Time{}
		return nil, 0, false
	}
	if !b.inquiredAt.IsZero() {
		if now.Sub(b.inquiredAt) < choreWait {
			return nil, thinkEvery, true
		}
		fmt.Printf("⚠ %s 問守衛攻城時間，沒有回答\n", b.charName)
		b.inquiredAt, b.nextInquiry = time.Time{}, now.Add(inquireRest)
		return nil, 0, false
	}
	for _, npc := range keepGuards[b.keep] {
		s, found := b.standNear(npc, now)
		if !found || b.at.distance(b.whereis(s.nameID, s.at)) > dealRange {
			continue
		}
		if id := b.npcNear(s.nameID); id != 0 {
			b.trip, b.inquiredAt = journey{}, now
			b.later(1500*time.Millisecond, npcAction(id, "askwartime"))
			return talkTo(id), 2 * time.Second, true
		}
		b.noWay[s.place] = now.Add(noWayFor)
	}
	if b.trip.why != whyInquire {
		reached := b.explore(farthest, int64(b.count(adenaID))/fareShare, now)
		best, from, least := stand{}, -1, float64(farthest)
		for _, npc := range keepGuards[b.keep] {
			for _, s := range b.crew.book.helpers[npc] {
				if i, cost := nearest(reached, s.place); i >= 0 && cost < least && now.After(b.noWay[s.place]) {
					best, from, least = s, i, cost
				}
			}
		}
		if from < 0 {
			b.nextInquiry = now.Add(inquireRest)
			return nil, 0, false
		}
		b.trip = b.tripFrom(reached, from, least, best.place, dealRange-1, whyInquire, now)
		b.trip.who, b.trip.apart = best.nameID, true
	}
	if pkt, wait, ok = b.travel(now); !ok {
		b.nextInquiry = now.Add(inquireRest)
	}
	return pkt, wait, ok
}

// onWarTime 記下守衛說的攻城時間：最後五個是年、月、日、時、分。
func (b *companion) onWarTime(castle int32, words []string, now time.Time) {
	if len(words) < 5 || b.crew.book == nil {
		return
	}
	var v [5]int
	for i, word := range words[len(words)-5:] {
		n, err := strconv.Atoi(word)
		if err != nil {
			fmt.Printf("⚠ 守衛說的攻城時間看不懂：%v\n", words)
			return
		}
		v[i] = n
	}
	next := time.Date(v[0], time.Month(v[1]), v[2], v[3], v[4], 0, 0, time.Local)
	if old, _ := b.crew.war.change(castle, func(s *battle) { s.next = next }); old.next.Equal(next) {
		return
	}
	if hold := b.crew.book.hold(castle); hold != nil {
		fmt.Printf("♜ %s 問到%s城下次攻城是 %s\n", b.charName, hold.name, next.Format("1/2 15:04"))
	}
	if castle == b.keep && b.returnBy(now).Before(b.nextAudit) {
		b.nextAudit = b.returnBy(now)
	}
}

// returnBy 是城主下次回城的時間：平常隔幾小時一次，開戰前一定要再去把錢領出來。
func (b *companion) returnBy(now time.Time) time.Time {
	next := now.Add(auditEvery)
	if r := b.realm(); !r.next.IsZero() {
		if last := r.next.Add(-lastAudit); now.Before(last) && last.Before(next) {
			return last
		}
	}
	return next
}

// wishName 是正在存錢買的東西叫什麼，印出來看的。
func (b *companion) wishName() string {
	if info := b.crew.book.items.Get(b.desire.item); info != nil {
		return info.Name
	}
	return "沒有"
}
