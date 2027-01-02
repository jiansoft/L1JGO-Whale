package main

import (
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"time"
	"unsafe"
)

func TestPathGoesAroundWalls(t *testing.T) {
	// x=5 是一道牆，只有 y=8 有缺口
	open := func(from point, h byte) bool {
		p := from.step(h)
		return p.x != 5 || p.y == 8
	}
	start, goal := point{0, 0}, point{10, 0}
	at := start
	steps := findPath(start, goal, 1, open, noToll)
	for _, h := range steps {
		if !open(at, h) {
			t.Fatalf("在 %v 往 %d 撞牆", at, h)
		}
		at = at.step(h)
	}
	if at.distance(goal) != 1 || len(steps) != 15 {
		t.Errorf("走 %d 步停在 %v，最短是 15 步走到旁邊", len(steps), at)
	}

	closed := func(from point, h byte) bool { return from.step(h).x != 5 }
	if at := walked(start, findPath(start, goal, 1, closed, noToll)); at.x != 4 {
		t.Errorf("過不去時停在 %v，應該在牆邊 x=4", at)
	}
	if steps := findPath(start, goal, 1, func(point, byte) bool { return false }, noToll); len(steps) != 0 {
		t.Error("四面都是牆還走得動")
	}
	if steps := findPath(start, start, 0, open, noToll); len(steps) != 0 {
		t.Error("已經到了還在走")
	}
}

// 暫存空間給下一次用的時候，不可以看到上一次留下來的東西。
func TestPathIgnoresLeftovers(t *testing.T) {
	type search struct {
		from, goal point
		pad        int32 // 大範圍和小範圍的暫存空間分開放，兩種都要試
		walls      map[point]bool
	}
	rng := rand.New(rand.NewPCG(1, 2))
	searches := make([]search, 60)
	for i := range searches {
		s := search{goal: point{rng.Int32N(80) - 40, rng.Int32N(80) - 40}, pad: padMin, walls: map[point]bool{}}
		if i%4 == 0 {
			s.pad = 150
		}
		for range rng.IntN(4000) {
			s.walls[point{rng.Int32N(160) - 80, rng.Int32N(160) - 80}] = true
		}
		searches[i] = s
	}
	find := func(s search) []byte {
		return findPathWithin(s.from, s.goal, 1, s.pad, func(at point, h byte) bool { return !s.walls[at.step(h)] }, noToll)
	}
	fresh := make([][]byte, len(searches))
	for i, s := range searches {
		pathScratches = sync.Pool{New: func() any { return new(pathScratch) }}
		wideScratch = make(chan *pathScratch, cap(wideScratch))
		fresh[i] = find(s)
	}
	for range 3 {
		for _, i := range rng.Perm(len(searches)) {
			if got := find(searches[i]); !slices.Equal(got, fresh[i]) {
				t.Fatalf("第 %d 條路用過的空間走 %v，全新的空間走 %v", i, got, fresh[i])
			}
		}
	}
}

func TestPathIsStraightAndAvoidsThreats(t *testing.T) {
	open := func(point, byte) bool { return true }
	start, goal := point{0, 0}, point{60, 0}
	steps := findPath(start, goal, 0, open, noToll)
	for _, h := range steps {
		if h != 2 {
			t.Fatalf("空地上應該直直往東走，卻走了 %v", steps)
		}
	}
	threat := point{30, 0}
	steps = findPath(start, goal, 0, open, avoiding([]point{threat}))
	at := start
	for _, h := range steps {
		if at = at.step(h); at.distance(threat) <= threatNear {
			t.Fatalf("走進 %v，離危險的怪物太近", at)
		}
	}
	if at != goal {
		t.Errorf("沒有走到目的地，停在 %v", at)
	}
}

// 威頓村莊東邊有一道很長的牆，直線只有一百多格，要往外繞四百多步才過得去。
func TestTakesLongWayAroundWall(t *testing.T) {
	b := growingCompanion(t, classKnight, 25)
	b.onTerrain(t)
	b.mapID, b.at, b.mode = 4, point{33893, 32613}, modeFree
	b.hp, b.maxHP = 400, 400
	now, to := time.Now(), point{34020, 32620}
	trip, ok := b.tripTo(place{4, to}, 2, whyHunt, now)
	if !ok {
		t.Fatal("走得到的地方卻說去不了")
	}
	b.trip = trip
	steps := 0
	for ; steps < 800 && b.at.distance(to) > 2; steps++ {
		_, wait, ok := b.travel(now)
		if !ok {
			t.Fatalf("走了 %d 步停在 %v", steps, b.at)
		}
		now = now.Add(wait)
	}
	if steps < 300 || steps >= 800 {
		t.Errorf("走了 %d 步，停在 %v", steps, b.at)
	}

	// 牆另一邊的怪物看得到打不到，不要為了牠繞一大圈
	b.at, b.trip, b.nextChart, b.path = point{33896, 32626}, journey{}, time.Time{}, path{}
	b.walk(point{33925, 32626}, 1)
	if n := len(b.path.steps); n > 100 {
		t.Errorf("為了牆另一邊的怪物要走 %d 步", n)
	}
}

// 隊長在牆的另一邊時，直線很近也要繞過去，不要走到牆邊又退回來。
func TestFollowsCaptainAroundWall(t *testing.T) {
	b, _ := squadOf(t)
	b.trip = journey{why: whySquad, bound: point{10, 0}}
	b.path = path{goal: point{10, 0}, steps: make([]byte, 100)}
	if !b.roundabout() {
		t.Error("要走一百步，是在繞遠路")
	}
	b.path.steps = b.path.steps[:10]
	if b.roundabout() {
		t.Error("快到了，可以直接走過去")
	}
}

func TestWalkFollowsPlannedPath(t *testing.T) {
	b := fighter(t, 5, 60)
	b.onTerrain(t)
	goal := point{b.at.x + 30, b.at.y}
	if _, _, ok := b.walk(goal, 2); !ok {
		t.Fatal("走不動")
	}
	planned := len(b.path.steps)
	if _, _, ok := b.walk(goal, 2); !ok || len(b.path.steps) != planned-1 {
		t.Errorf("第二步應該照著原本的路線走，剩 %d 步變成 %d 步", planned, len(b.path.steps))
	}
	next := b.at.step(b.path.steps[0])
	b.observe(objectPacket(objectSpec{id: 50, at: next, name: "路人"})) // 有人擋在前面
	if _, _, ok := b.walk(goal, 2); !ok || b.at == next {
		t.Error("前面有人時應該繞過去")
	}
	for range 80 {
		if _, _, ok := b.walk(goal, 2); !ok {
			break
		}
	}
	if b.at.distance(goal) > 2 {
		t.Errorf("停在 %v，沒有走到 %v", b.at, goal)
	}
	if _, _, ok := b.walk(goal, 2); ok {
		t.Error("到了還在走")
	}
}

func TestDoesNotStepOnPortals(t *testing.T) {
	b := fighter(t, 5, 60)
	b.onTerrain(t)
	entrance := point{32477, 32851} // 說話之島地監的入口
	b.mapID, b.at = 0, point{32483, 32857}
	open := b.opening(point{}, nil)
	from := entrance.step(4)
	if open(from, 0) {
		t.Error("路過時踩到傳送點")
	}
	if !b.opening(entrance, nil)(from, 0) {
		t.Error("要去的就是傳送點，應該可以踩")
	}
	if !b.crew.book.portals[0][entrance] {
		t.Error("沒有登記傳送點")
	}
}

// 隔著牆的怪物直線很近，走過去卻很遠；應該先打走得比較快的。
func TestCountsTheWayAroundWalls(t *testing.T) {
	b := fighter(t, 20, 600)
	b.onTerrain(t)
	b.mapID, b.at = valleyCave, point{32871, 32866}
	var hidden, open point
	for x := b.at.x - 12; x <= b.at.x+12; x++ {
		for y := b.at.y - 12; y <= b.at.y+12; y++ {
			at := point{x, y}
			if !b.crew.maps.IsPassablePoint(b.mapID, x, y) {
				continue
			}
			steps, ok := b.trek(at)
			switch gap := b.at.distance(at); {
			case ok && !b.seesAt(at) && gap <= 9 && steps > 24:
				hidden = at
			case ok && b.seesAt(at) && gap == 12 && steps < 16:
				open = at
			}
		}
	}
	if hidden == (point{}) || open == (point{}) {
		t.Fatalf("地監裡找不到適合的位置：%v %v", hidden, open)
	}
	b.wild(t, mobID, wolfID, hidden)
	b.wild(t, mobID+1, wolfID, open)
	if id, _ := b.prey(time.Now()); id != mobID+1 {
		t.Errorf("該打 %v 的，不是牆後面 %v 的，選了 %d（打得贏：%v、%v）", open, hidden, id, b.winnable(mobID, time.Now()), b.winnable(mobID+1, time.Now()))
	}
}

// 威頓往北只有一條三格寬的通道，剛好有幾個人站在那裡時，以前會往西繞四百步，繞一圈回來又遇到別人，一直打轉。
func TestCrowdInNarrowPassIsWaitedOut(t *testing.T) {
	b := growingCompanion(t, classKnight, 26)
	b.onTerrain(t)
	b.mapID, b.at, b.mode = 4, point{33697, 32502}, modeFree
	b.hp, b.maxHP = 400, 400
	now, entrance := time.Now(), point{33631, 32369}
	direct, ok := b.trek(entrance)
	if !ok {
		t.Fatal("走不到洞穴入口")
	}
	trip, ok := b.tripTo(place{4, entrance}, 0, whyHunt, now)
	if !ok {
		t.Fatal("走得到的地方卻說去不了")
	}
	b.trip, b.trip.bound = trip, entrance
	pass := point{33659, 32474}
	for i, dx := range []int32{-2, -1, 0, 1, 2} {
		b.stand(int32(7000+i), point{pass.x + dx, pass.y})
	}
	way := b.route(entrance, 0, b.occupied(), avoiding(nil), now)
	if walked(b.at, way) != entrance || len(way) > direct+mostDetour {
		t.Fatalf("直接走要 %d 步，窄路有人時卻走 %d 步，停在 %v", direct, len(way), walked(b.at, way))
	}
	waited := 0
	for range direct {
		pkt, _, moving := b.walk(entrance, 0)
		if !moving {
			t.Fatalf("在 %v 就不走了", b.at)
		}
		if pkt == nil {
			if waited++; waited == 3 {
				if b.at.distance(pass) > 3 {
					t.Errorf("離窄路還有 %d 格就停下來等", b.at.distance(pass))
				}
				for id := range b.actors { // 站在那裡的人走開了
					delete(b.actors, id)
				}
			}
		}
	}
	if waited != 3 || b.at.distance(entrance) > 10 {
		t.Errorf("等了 %d 次，最後在 %v，應該快到 %v", waited, b.at, entrance)
	}
}

// 隊長就在通道另一頭，直線不到二十格時也一樣：不要因為通道上站了人，就往西南繞四百多步去找 TA。
func TestCrowdBeforeNearbyCaptainIsWaitedOut(t *testing.T) {
	b := growingCompanion(t, classKnight, 33)
	b.onTerrain(t)
	captain, now := point{33657, 32461}, time.Now()
	for _, from := range []point{{33661, 32477}, {33643, 32478}, {33675, 32473}} {
		b.mapID, b.at, b.mode, b.path, b.nextChart = 4, from, modeFree, path{}, time.Time{}
		b.trip = journey{why: whySquad, place: place{4, captain}, bound: captain}
		direct := len(b.route(captain, squadNear, nil, noToll, now))
		taken := map[point]bool{}
		for x := int32(33650); x <= 33668; x++ { // 整條通道都站了人
			taken[point{x, 32470}] = true
		}
		delete(taken, from)
		for _, when := range []time.Time{now, now.Add(time.Second)} { // 過一下再找一次也一樣
			b.path = path{}
			way := b.route(captain, squadNear, taken, noToll, when)
			if walked(from, way).distance(captain) > squadNear || len(way) > direct+mostDetour {
				t.Errorf("從 %v 直接走要 %d 步，通道有人時卻走 %d 步，停在 %v", from, direct, len(way), walked(from, way))
			}
		}
	}
}

// 很多隊伍同時走到地下洞穴的入口時，擠不進去的人在旁邊等，不要把入口當成不通、掉頭走別條路。
func TestQueuesAtCrowdedEntrance(t *testing.T) {
	b := growingCompanion(t, classKnight, 26)
	b.onTerrain(t)
	field := camps[slices.IndexFunc(camps, camp.deep)].field
	b.mapID, b.at, b.mode = 4, point{32565, 33440}, modeFree
	b.hp, b.maxHP = 400, 400
	now := time.Now()
	trip, ok := b.tripTo(field, squadNear, whySquad, now)
	if !ok || len(trip.legs) == 0 {
		t.Fatal("去不了地下洞穴")
	}
	b.trip = trip
	entrance := trip.legs[0].at
	id := int32(7000)
	for dx := int32(-4); dx <= 4; dx++ {
		for dy := int32(-4); dy <= 4; dy++ {
			if dx != 0 || dy != 0 {
				b.stand(id, point{entrance.x + dx, entrance.y + dy})
				id++
			}
		}
	}
	for range 60 {
		now = now.Add(500 * time.Millisecond)
		if _, _, ok := b.travel(now); !ok || len(b.noWay) > 0 {
			t.Fatalf("在 %v 放棄了，記成不通的地方：%v", b.at, b.noWay)
		}
	}
	for id := range b.actors { // 前面的人都進去了
		delete(b.actors, id)
	}
	for range 40 {
		now = now.Add(500 * time.Millisecond)
		b.travel(now)
	}
	if b.at != entrance {
		t.Errorf("人走光了還沒進去，停在 %v", b.at)
	}

	b.trip, b.at = trip, point{32565, 33440}
	for i := range int32(81) {
		b.stand(7000+i, point{entrance.x - 4 + i%9, entrance.y - 4 + i/9})
	}
	gaveUp := false
	for range 400 {
		now = now.Add(500 * time.Millisecond)
		if b.travel(now); len(b.noWay) > 0 {
			gaveUp = true
			break
		}
	}
	if !gaveUp {
		t.Error("一直擠不進去，應該放棄")
	}
}

// 超過 128 位元組時 map 只放指標；縮到以內會整份放進去，反而更佔記憶體。
func TestActorStaysOutOfMap(t *testing.T) {
	if size := unsafe.Sizeof(actor{}); size <= 128 {
		t.Errorf("actor 只有 %d 位元組，map 會連空位都預留整份", size)
	}
}
