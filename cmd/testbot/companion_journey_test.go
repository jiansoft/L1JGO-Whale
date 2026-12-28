package main

import (
	"math"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// arrive 讓機器人被傳送到 at。
func (b *companion) arrive(at place) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_WORLD)
	w.WriteH(uint16(at.mapID))
	b.observe(w.Bytes())
	b.observe(objectPacket(objectSpec{id: b.id, at: at.at, name: b.charName}))
}

// finish 一直照 travel 走，遇到傳送師與傳送點就當成伺服器把人送過去，回傳最後停在哪裡。
func (b *companion) finish(t *testing.T) place {
	t.Helper()
	now := time.Now()
	for range 5000 {
		if len(b.trip.legs) > 0 {
			g := b.trip.legs[0]
			if g.stepped() && b.at == g.at {
				b.arrive(place{g.toMap, g.to})
			} else if !g.stepped() && b.mapID == g.mapID && b.at.distance(g.at) <= dealRange {
				b.observe(objectPacket(objectSpec{id: mobID, at: g.at, name: g.nameID}))
				pkt, _, ok := b.travel(now)
				if !ok || pkt == nil {
					t.Fatal("到了傳送師旁邊沒有對話")
				}
				r := packet.NewReader(pkt.RawBytes())
				if r.ReadD() != mobID || r.ReadS() != g.action {
					t.Fatal("傳送的對話不對")
				}
				b.arrive(place{g.toMap, g.to})
			}
		}
		if _, _, ok := b.travel(now); !ok {
			break
		}
	}
	return place{b.mapID, b.at}
}

func TestLeavesBeginnerVillageWhenStrong(t *testing.T) {
	now := time.Now()
	b := fighter(t, 1, 19)
	b.onTerrain(t)
	b.at = point{32689, 32842}
	b.give(t, 1, adenaID, 20000, "")
	b.give(t, 2, healPotionID, 20, " (20)")
	b.nextTrip = time.Time{}
	if !b.seekGround(now) || b.trip.mapID != 2005 {
		t.Errorf("1 級不該離開新手村，卻要去 %v", b.trip.place)
	}
	b.level, b.hp, b.maxHP, b.ac = 25, 350, 350, -10
	var trip journey
	left := 0
	for range 5 { // 選地點帶一點亂數，偶爾會先挑新手村的邊緣，所以看多數
		b.nextTrip = time.Time{}
		if b.seekGround(now) && b.trip.mapID != 2005 {
			left++
			trip = b.trip
		}
	}
	if left < 3 {
		t.Fatalf("25 級選了五次，只有 %d 次離開新手村", left)
	}
	b.trip = trip
	if at := b.finish(t); at.mapID != trip.mapID || at.at.distance(trip.at) > trip.reach {
		t.Errorf("要去 %v，卻停在 %v", trip.place, at)
	}
}

func TestLeavesPlacesTooDangerous(t *testing.T) {
	now := time.Now()
	oren := place{4, point{34055, 32300}} // 歐瑞附近都是二十幾級的怪
	b := fighter(t, 6, 90)
	b.onTerrain(t)
	b.give(t, 1, adenaID, 20000, "")
	b.mapID, b.at = oren.mapID, oren.at
	if !b.seekGround(now) {
		t.Fatal("6 級在歐瑞沒有怪可以打，應該換地方")
	}
	if name := b.crew.book.placeName(b.trip.place); name == "歐瑞村莊" {
		t.Errorf("還留在%s", name)
	}
	reached := b.survey(farthest, now)
	i, _ := nearest(reached, b.trip.place)
	if peril := b.hazard(reached, i) + b.perils(b.trip.mapID, reached[i].at, b.trip.at); peril > mostPeril+1 {
		t.Errorf("路上會遇到 %.1f 隻打不贏的怪物", peril)
	}
	weak := fighter(t, 1, 19)
	weak.onTerrain(t)
	weak.mapID, weak.at = oren.mapID, oren.at
	if weak.seekGround(now) && weak.perils(weak.mapID, weak.at, weak.trip.at) > mostPeril {
		t.Errorf("1 級跑去 %v 送死", weak.trip.place)
	}
}

func TestDoesNotTravelToShopEarly(t *testing.T) {
	b := fighter(t, 1, 19)
	b.onTerrain(t)
	b.give(t, 1, adenaID, 10000, "")
	b.give(t, 2, healPotionID, 20, " (20)")
	b.at, b.nextFarShop = point{32689, 32842}, time.Time{}
	if m, trip, ok := b.planShopping(shopRange, time.Now()); ok && (m.mapID != b.mapID || len(trip.legs) > 0) {
		t.Errorf("1 級就跑到 %v 去買東西", m.place)
	}
}

func TestTravelsAcrossMaps(t *testing.T) {
	now := time.Now()
	b := fighter(t, 20, 250)
	b.onTerrain(t)
	b.give(t, 1, adenaID, 50000, "")
	b.mapID, b.at = 0, point{32600, 32942}  // 說話之島村莊
	inside := place{1, point{32669, 32804}} // 地監 1 樓的入口旁邊
	trip, ok := b.tripTo(inside, 2, whyOwner, now)
	if !ok || len(trip.legs) != 1 || !trip.legs[0].stepped() {
		t.Fatalf("從村莊到地監應該走進入口就好，卻是 %+v", trip.legs)
	}
	b.trip = trip
	if at := b.finish(t); at.mapID != 1 || at.at.distance(inside.at) > 2 {
		t.Errorf("停在 %v", at)
	}
	if _, ok := b.tripTo(place{17408, point{32743, 32803}}, 2, whyOwner, now); ok {
		t.Error("旅館房間沒有鑰匙進不去")
	}
}

func TestSpotsKeepMonsterCount(t *testing.T) {
	b := fighter(t, 5, 60)
	want, got := 0.0, 0.0
	for _, g := range b.crew.book.grounds {
		want += float64(g.count)
	}
	for _, s := range b.crew.book.spots {
		for _, h := range s.herds {
			got += h.count
		}
	}
	if diff := got - want; diff > 1 || diff < -1 {
		t.Errorf("切成一區一區之後有 %.1f 隻，原本是 %.1f 隻", got, want)
	}
}

func TestHuntsOrderedMonsters(t *testing.T) {
	now := time.Now()
	b := fighter(t, 20, 250)
	b.onTerrain(t)
	b.give(t, 2, healPotionID, 20, " (20)")
	b.wants, b.wantsBy = map[int32]bool{goblinID: true}, time.Now().Add(time.Hour)
	for range 5 {
		trip, ok := b.huntTrip(false, now)
		if !ok || b.favorite(b.crew.book.spots[trip.spot], b.reward).NpcID != goblinID {
			t.Fatal("主人交代要打哥布林，卻去了別的地方")
		}
	}
}

func TestFindsOwnerFromMates(t *testing.T) {
	now := time.Now()
	b := fighter(t, 10, 120)
	b.onTerrain(t)
	b.mode = modeFollow
	b.follow(now)
	if b.trip.why != "" {
		t.Error("不知道主人在哪，不該亂跑")
	}
	b.crew.sighted(place{2005, point{b.at.x + 30, b.at.y}}, now)
	if pkt, _ := b.follow(now); pkt == nil || b.trip.why != whyOwner {
		t.Error("隊友看到主人了，應該過去找")
	}
	b.observe(objectPacket(objectSpec{id: ownerID, at: point{b.at.x + 1, b.at.y}, name: "主人"}))
	b.follow(now)
	if b.trip.why != "" || !b.lostSince.IsZero() {
		t.Error("找到主人之後不用再找")
	}
}

func TestPlaceNames(t *testing.T) {
	b := fighter(t, 5, 60)
	for at, want := range map[place]string{
		{0, point{32600, 32942}}: "說話之島", {4, point{33435, 32810}}: "奇岩村莊",
		{8, point{32750, 32800}}: "古魯丁地監 2 樓", {36, point{32700, 32800}}: "龍之谷地監 6 樓",
	} {
		if got := b.crew.book.placeName(at); got != want {
			t.Errorf("%v 叫做「%s」，應該是「%s」", at, got, want)
		}
	}
}

func TestSharesWhereMonstersAre(t *testing.T) {
	now := time.Now()
	a := fighter(t, 8, 100)
	b := fighter(t, 8, 100)
	b.crew, b.charName = a.crew, "乙"
	i, ok := a.crew.book.spotAt[place{beginnerMap, point{32560, 32840}}]
	if !ok {
		t.Fatal("新手村西邊應該有怪物")
	}
	s := a.crew.book.spots[i]
	if v := b.crew.scouted(b.charName, now)(i, s); v != 1 {
		t.Errorf("還沒有人看過，不該影響判斷：%v", v)
	}
	a.at = point{32580, 32860}
	a.countHerds(now)
	empty := b.crew.scouted(b.charName, now)(i, s)
	usual := 0.0
	for _, h := range s.herds {
		usual += h.count
	}
	for k := range int32(usual) {
		a.wild(t, mobID+k, goblinID, point{32570 + k%10, 32855 + k/10})
	}
	a.countHerds(now.Add(2 * countEvery))
	full := b.crew.scouted(b.charName, now.Add(2*countEvery))(i, s)
	if empty >= 0.8 || full <= 1 {
		t.Errorf("剛看過是空的 %v，看到很多怪 %v", empty, full)
	}
	if stale := b.crew.scouted(b.charName, now.Add(2*regrow))(i, s); stale != 1 {
		t.Errorf("很久以前看到的還算數：%v", stale)
	}
	a.trip = journey{why: whyHunt, spot: i}
	a.report(now.Add(2 * countEvery))
	if v := b.crew.scouted(b.charName, now.Add(2*countEvery))(i, s); v >= full {
		t.Error("隊友已經要去那一區了，應該分散開來")
	}
}

// 怪物只會出現在能走的格子上，牆壁那一半的份量要算到另一半。
func TestCountsMonstersOnWalkableGround(t *testing.T) {
	foe := &data.NpcTemplate{Name: "怪"}
	grounds := []ground{{at: point{40, 20}, span: point{40, 19}, mapID: 4, count: 30, foe: foe}}
	spots, index := spotsOf(grounds, func(_ int16, x, _ int32) bool { return x >= blockSize })
	if _, ok := index[place{4, point{0, 0}}]; ok {
		t.Error("整區都是牆，不該算有怪物")
	}
	total := 0.0
	for _, s := range spots {
		total += s.herds[0].count
	}
	if math.Abs(total-30) > 0.01 {
		t.Errorf("總數應該還是 30 隻，卻是 %.1f", total)
	}
	i, ok := index[place{4, point{blockSize, 0}}]
	if !ok || spots[i].herds[0].count < 25 {
		t.Errorf("怪物應該都在能走的那一區：%+v", spots)
	}
}

func TestMazesTakeLongerToWalk(t *testing.T) {
	if n := (spot{open: 0.2}).winding(); n < 2 {
		t.Errorf("大多是牆的地方要繞路，卻只算 %.1f 倍", n)
	}
	if n := (spot{open: 0.95}).winding(); n != 1 {
		t.Errorf("空曠的地方不用繞，卻算了 %.1f 倍", n)
	}
}

// 路上有打不贏的怪物時，看到就繞開、看不到又走回來。走了很多步都沒有更靠近就放棄，不要一直打轉。
func TestGivesUpWalkingInCircles(t *testing.T) {
	b := growingCompanion(t, classKnight, 14)
	b.onTerrain(t)
	b.mapID, b.at, b.mode = 4, rally.at, modeFree
	now := time.Now()
	to := place{4, point{rally.at.x - 60, rally.at.y + 10}}
	trip, ok := b.tripTo(to, 3, whyHunt, now)
	if !ok {
		t.Fatal("走得到的地方卻說去不了")
	}
	b.trip = trip
	b.trip.headway(40)
	for range mostWasted / 2 { // 走近又退回來
		b.trip.headway(41)
		b.trip.headway(45)
	}
	if _, _, ok := b.travel(now); !ok {
		t.Fatal("還沒走太多冤枉路，應該繼續走")
	}
	b.trip.headway(60)
	if _, _, ok := b.travel(now); ok || b.trip.why != "" {
		t.Error("一直沒有更靠近，應該放棄這趟路")
	}
	if !now.Before(b.noWay[to]) {
		t.Error("短時間內不要再去同一個地方")
	}
}

// 選路時由近到遠看，每一道門只留最近的走法；隔著櫃台的傳送師也算走得到。
func TestSurveysNearestFirst(t *testing.T) {
	b, _ := squadOf(t)
	b.give(t, 910, adenaID, 100_000, "")
	b.mapID, b.at = 4, rally.at
	reached := b.survey(farthest, time.Now())
	if len(reached) < 100 {
		t.Fatalf("只看得到 %d 個地方", len(reached))
	}
	seen := map[int]bool{}
	for i, r := range reached[1:] {
		if r.cost < reached[i].cost {
			t.Fatalf("第 %d 個比前一個近", i+1)
		}
		if seen[r.gate] {
			t.Fatalf("第 %d 道門出現兩次", r.gate)
		}
		seen[r.gate] = true
	}
}
