package main

import (
	"cmp"
	"maps"
	"slices"
	"testing"
	"time"
)

// gatesOfKent 站在肯特城旁邊，四周有城門、窄縫、傳送點和真的地形。
func gatesOfKent(t testing.TB) (b *companion, hold *stronghold) {
	t.Helper()
	if err := testForts(); err != nil {
		t.Fatal(err)
	}
	book, err := testBook()
	if err != nil {
		t.Fatal(err)
	}
	terrain, err := testTerrain()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(book.holds, func(s *stronghold) bool { return s.id == 1 })
	hold = book.holds[i]
	b = &companion{crew: &crew{book: book, maps: terrain}, mapID: hold.mapID, at: hold.low}
	return b, hold
}

// 先用小對照表排除的結果，要和每一格都查表一樣。
func TestSieveChangesNothing(t *testing.T) {
	b, hold := gatesOfKent(t)
	plain := *b.crew.book
	plain.odd = nil
	slow := &companion{crew: &crew{book: &plain, maps: b.crew.maps}, mapID: b.mapID, at: b.at}
	taken := map[point]bool{}
	for x := hold.low.x; x < hold.high.x; x += 3 {
		taken[point{x, hold.tower.y}] = true
	}
	blocked, checked := 0, 0
	for _, sieging := range []bool{false, true} {
		b.sieging, slow.sieging = sieging, sieging
		fast, want := b.opening(hold.tower, taken), slow.opening(hold.tower, taken)
		for x := hold.low.x - 30; x <= hold.high.x+30; x++ {
			for y := hold.low.y - 30; y <= hold.high.y+30; y++ {
				for h := range byte(8) {
					from := point{x, y}
					got := fast(from, h)
					if got != want(from, h) {
						t.Fatalf("攻城 %v，從 %v 往 %d 走：%v", sieging, from, h, got)
					}
					checked++
					if !got && b.crew.maps.IsPassableIgnoreOccupant(b.mapID, x, y, int(h)) {
						blocked++
					}
				}
			}
		}
	}
	if blocked == 0 {
		t.Errorf("看了 %d 次都沒有被門或人擋住，測不出差別", checked)
	}
}

// 對照表不可以漏掉放進去的格子，也不能常常看錯。
func TestSieveRarelyCriesWolf(t *testing.T) {
	for _, n := range []int{0, 1, 40, 5000} {
		s, in := newSieve(n), map[point]bool{}
		for i := range int32(n) {
			p := point{32700 + i%70, 32800 + i/70}
			s.add(p)
			in[p] = true
		}
		wrong, asked := 0, 0
		for x := int32(32600); x < 32900; x++ {
			for y := int32(32700); y < 33000; y++ {
				p := point{x, y}
				switch has := s.has(p); {
				case in[p] && !has:
					t.Fatalf("%d 格：漏掉 %v", n, p)
				case !in[p]:
					asked++
					if has {
						wrong++
					}
				}
			}
		}
		if wrong*20 > asked {
			t.Errorf("%d 格：%d 次裡看錯 %d 次", n, asked, wrong)
		}
	}
}

// bigSquad 是一支五個人的隊伍，混在 people 個人裡。
func bigSquad(people int, now time.Time) *companion {
	c := crowd(people, now)
	c.cfg.goal = 45
	c.squads, c.bands = map[string]member{}, map[string]map[string]bool{"路人0001": {}}
	for _, who := range []string{"路人0003", "路人0005", "路人0007", "路人0009"} {
		c.squads[who] = member{captain: "路人0001", since: now}
		c.bands["路人0001"][who] = true
	}
	far := c.posts["路人0009"]
	far.at.x += 500
	c.posts["路人0009"] = far
	return squadMate(c, "路人0003")
}

func squadMate(c *crew, name string) *companion {
	return &companion{TestClient: &TestClient{charName: name}, crew: c, mode: modeFree, class: classKnight, level: sailLevel + 3, mapID: rally.mapID, at: rally.at}
}

// 人多時看快照、人少時看名冊，看到的隊友要一樣；中途不看了也可以。
func TestBesideSeesTheSquad(t *testing.T) {
	want := []string{"路人0001", "路人0005", "路人0007"} // 不包括自己和走遠的
	for _, people := range []int{boardFrom, boardFrom + 50} {
		b := bigSquad(people, time.Now())
		b.crew.redraw()
		if snapshot := b.crew.glimpse() != nil; snapshot != (people > boardFrom) {
			t.Fatalf("%d 人：有沒有快照 %v", people, snapshot)
		}
		if got := slices.Sorted(maps.Keys(b.squad(squadReach))); !slices.Equal(got, want) {
			t.Errorf("%d 人：看到 %v", people, got)
		}
		for stop := 1; stop <= len(want); stop++ {
			seen := 0
			for range b.beside(squadReach) {
				if seen++; seen == stop {
					break
				}
			}
			if seen != stop {
				t.Errorf("%d 人：看了 %d 個就停，卻看了 %d 個", people, stop, seen)
			}
		}
		captain := squadMate(b.crew, "路人0001")
		if got := slices.Sorted(maps.Keys(captain.band())); !slices.Equal(got, []string{"路人0003", "路人0005", "路人0007", "路人0009"}) || !captain.teamed() {
			t.Errorf("%d 人：隊長看到 %v，在隊伍裡 %v", people, got, captain.teamed())
		}
		for range captain.followers() {
			break
		}
		if b.mode = modeFollow; len(b.squad(squadReach)) != 0 {
			t.Errorf("%d 人：沒有編隊時不該有隊友", people)
		}
	}
}

func BenchmarkSquadHelp(b *testing.B) {
	c := bigSquad(6000, time.Now())
	c.crew.redraw()
	b.ReportAllocs()
	for b.Loop() {
		c.squadHelp(squadReach)
	}
}

func BenchmarkFindPathByCastle(b *testing.B) {
	c, hold := gatesOfKent(b)
	taken := map[point]bool{}
	for i := range int32(40) {
		taken[point{hold.low.x + i, hold.low.y + i*2%30}] = true
	}
	goal := point{hold.high.x + 20, hold.high.y + 20}
	b.ReportAllocs()
	for b.Loop() {
		findPath(c.at, goal, 1, c.opening(goal, taken), noToll)
	}
}

// 不管放進去的順序，都要從最近的開始拿。
func TestQueueGivesNearestFirst(t *testing.T) {
	var q queue
	var want []arrival
	for i := range 200 {
		a := arrival{gate: i, cost: float64(i * 37 % 50)}
		q.push(a)
		want = append(want, a)
	}
	slices.SortFunc(want, func(p, q arrival) int { return cmp.Or(cmp.Compare(p.cost, q.cost), cmp.Compare(p.gate, q.gate)) })
	for i, w := range want {
		if got := q.pop(); got != w {
			t.Fatalf("第 %d 個拿到 %+v，應該是 %+v", i, got, w)
		}
	}
	if len(q) != 0 {
		t.Errorf("還剩 %d 個", len(q))
	}
}

func BenchmarkSurvey(b *testing.B) {
	c, _ := gatesOfKent(b)
	from := place{c.mapID, c.at}
	all := func(gate) bool { return true }
	c.crew.survey(from, farthest, all) // 先讀好地圖
	b.ReportAllocs()
	for b.Loop() {
		c.crew.survey(from, farthest, all)
	}
}

// 人多時家當一秒盤點一次，人少時馬上反應。
func TestShowGoodsOncePerSecond(t *testing.T) {
	now := time.Now()
	for _, people := range []int{boardFrom, boardFrom + 50} {
		b := bigSquad(people, now)
		b.crew.redraw()
		b.showGoods(now)
		b.assets.gifts = -1
		b.showGoods(now.Add(stockFor / 2))
		if kept := b.assets.gifts == -1; kept != (people > boardFrom) {
			t.Errorf("%d 人：半秒後沒有重看 %v", people, kept)
		}
		if b.showGoods(now.Add(2 * stockFor)); b.assets.gifts == -1 {
			t.Errorf("%d 人：過了一秒要重看", people)
		}
	}
}
