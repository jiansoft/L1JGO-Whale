package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"time"
)

// ============================================================
// 出征的地方要開幾個位子 — 看再多一個人去能多賺多少
//
// 怪物的出生點要沒有人看得到才會重生，所以人越多，重生得越少。正式伺服器上量到的：
// 地下一樓有一百人時整層每分鐘一共賺四萬六千經驗，兩百二十人時只剩兩萬九千；地下三樓到一百五十人還一直增加。
// 適合幾個人要看地形、怪物和大家的等級，寫死的數字跟不上，所以隔一陣子重算：
// 每個人賺的經驗乘上「還有多少怪物沒有人看著」，比別的地方好就多開幾個位子，比較差就收回來。
// ============================================================

const (
	watchReach = 18   // 伺服器的規則：橫直加起來在幾格內就是看得到
	floorGap   = 10   // 每隔幾格挑一格來看有沒有人看著
	crowdFull  = 0.7  // 出生點有這麼多被人看著時，再多人去也不會多賺
	seatRich   = 1.25 // 多一個人去的好處是別的地方的幾倍以上，就多開
	seatPoor   = 0.8  // 不到幾倍，就收回來
	seatStep   = 6    // 一次增減幾分之一
	seatMost   = 3    // 最多開到原本的幾倍
	seatHalf   = 2    // 最少留原本的幾分之一：到處都要有人
	seatFew    = 10   // 收回來也至少留這麼多，剛好兩隊；比較過的人不到這麼多時，數字不準，先不增減
)

// seating 是各個出征的地方現在開幾個位子，和這一輪開始時每個人的經驗。
type seating struct {
	path  string      // 存到哪裡，空的代表不存檔
	room  map[int]int // 基地 → 開幾個；還沒調整過的照 camps 寫的
	since time.Time
	start map[string]stake
	crops map[int]crop
}

func seatsPath(notes string) string { return filepath.Join(filepath.Dir(notes), "seats.json") }

// seatKey 是存檔時用來認基地的名稱；camps 的順序每一版都可能不同，不能用第幾個。
func seatKey(k camp) string {
	return fmt.Sprintf("%d:%d,%d→%d:%d,%d %d級", k.mapID, k.at.x, k.at.y, k.field.mapID, k.field.at.x, k.field.at.y, k.from)
}

// roomWithin 是第 i 個基地最少與最多開幾個位子。
func roomWithin(i int) (least, most int) {
	room := camps[i].room
	return max(room/seatHalf, min(seatFew, room)), room * seatMost
}

// open 讀回上次調整好的位子，之後有變動就存到 path。從頭調整很慢：一次只多開六分之一，巨人那裡花了七十分鐘才從 20 個回到 60 個。
func (s *seating) open(path string) error {
	var saved map[string]int
	raw, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(raw, &saved)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("讀取出征的地方開幾個位子 %s: %w", path, err)
	}
	s.path, s.room, s.crops = path, map[int]int{}, map[int]crop{}
	for _, i := range pitOrder {
		if n, ok := saved[seatKey(camps[i])]; ok {
			least, most := roomWithin(i)
			s.room[i] = min(max(n, least), most)
		}
	}
	return nil
}

// save 把現在的位子存起來。
func (s *seating) save() {
	if s.path == "" {
		return
	}
	kept := make(map[string]int, len(s.room))
	for i, n := range s.room {
		kept[seatKey(camps[i])] = n
	}
	raw, err := json.Marshal(kept)
	if err == nil {
		err = swapIn(s.path, raw)
	}
	if err != nil {
		fmt.Println("⚠ 存不了出征的地方開幾個位子：", err)
	}
}

// stake 是一個人在這一輪開始時的情況。
type stake struct {
	camp  int
	level byte
	exp   int64
}

// crop 是在一個地方的 people 個人賺到的，和同樣等級的人在別的地方賺到的。每一輪減半再加上新的，才不會看一時的運氣。
type crop struct{ won, owed, people float64 }

func (c crop) fade() crop { return crop{c.won / 2, c.owed / 2, c.people / 2} }

// takings 是各個等級一共賺了多少、有幾個人。
type takings [math.MaxUint8 + 1]struct {
	exp    float64
	people int
}

func (t *takings) add(level byte, exp float64) {
	t[level].exp += exp
	t[level].people++
}

// at 是第 i 個基地現在開幾個位子。
func (s *seating) at(i int) int {
	if n, set := s.room[i]; set {
		return n
	}
	return camps[i].room
}

// peers 是等級和 level 差不多、不在 here 的人平均賺多少；人太少比不準時 ok 是 false。
func (t *takings) peers(here *takings, level int) (each float64, ok bool) {
	for gap := 1; gap <= squadGap; gap++ {
		exp, people := 0.0, 0
		for i := max(level-gap, 0); i <= min(level+gap, len(t)-1); i++ {
			exp += t[i].exp - here[i].exp
			people += t[i].people - here[i].people
		}
		if people >= gaugeFew {
			return exp / float64(people), true
		}
	}
	return 0, false
}

// measurePits 每隔 gaugeRound 看一次每個出征的地方該增減幾個位子。呼叫端要持有 mu。
func (c *crew) measurePits(h *headcount, now time.Time) {
	s := &c.seats
	if c.book == nil || !s.since.IsZero() && now.Sub(s.since) < gaugeRound {
		return
	}
	last := s.start
	s.since, s.start = now, map[string]stake{}
	for who, p := range c.present() {
		if home, had := c.lodgings[who]; had && !p.mentor && p.exp > 0 && p.level >= sailLevel {
			s.start[who] = stake{home.camp, p.level, p.exp}
		}
	}
	if len(last) == 0 {
		return
	}
	watched := c.watched()
	var all takings
	each := make([]takings, len(camps))
	for who, was := range last {
		if is, here := s.start[who]; here && is.camp == was.camp {
			extra := float64(is.exp-was.exp) * max(1-watched[was.camp]/crowdFull, 0)
			all.add(was.level, extra)
			each[was.camp].add(was.level, extra)
		}
	}
	if s.room == nil {
		s.room, s.crops = map[int]int{}, map[int]crop{}
	}
	moved := false
	for _, i := range pitOrder {
		mine, sum := &each[i], s.crops[i].fade()
		for level, l := range mine {
			if l.people == 0 {
				continue
			}
			if other, ok := all.peers(mine, level); ok {
				sum = crop{sum.won + l.exp, sum.owed + other*float64(l.people), sum.people + float64(l.people)}
			}
		}
		if s.crops[i] = sum; sum.people < seatFew {
			continue
		}
		before, worth := s.at(i), sum.won/max(sum.owed, 1)
		step := max(before/seatStep, squadMost+1)
		least, most := roomWithin(i)
		switch {
		case worth >= seatRich && h.lodged[i]*10 >= before*9: // 還有空位時先不用加
			s.room[i] = min(before+step, most)
		case worth <= seatPoor && h.lodged[i] <= before: // 上次收回的人還沒走完，先不再收
			s.room[i] = max(before-step, least)
		}
		if after := s.at(i); after != before {
			moved = true
			fmt.Printf("⌂ %s %s住 %d 人，%.0f%% 的怪物有人看著，多一個人去的好處是別處的 %.1f 倍：位子 %d → %d\n",
				now.Format(time.TimeOnly), c.pitName(i), h.lodged[i], watched[i]*100, worth, before, after)
		}
	}
	if moved {
		s.save()
	}
}

// watched 是每個基地附近的怪物，出生的地方有幾成被人看著。呼叫端要持有 mu。
func (c *crew) watched() []float64 {
	crowd := map[boardKey][]point{}
	for _, p := range c.present() {
		k := boardKey{p.mapID, p.at.x / boardCell, p.at.y / boardCell}
		crowd[k] = append(crowd[k], p.at)
	}
	seen := func(mapID int16, at point) bool {
		for cx := (at.x - watchReach) / boardCell; cx <= (at.x+watchReach)/boardCell; cx++ {
			for cy := (at.y - watchReach) / boardCell; cy <= (at.y+watchReach)/boardCell; cy++ {
				for _, p := range crowd[boardKey{mapID, cx, cy}] {
					if p.steps(at) <= watchReach {
						return true
					}
				}
			}
		}
		return false
	}
	share := make([]float64, len(camps))
	for i, k := range camps {
		total, hidden := 0.0, 0.0
		for _, s := range c.book.spots {
			if k.deep() && !k.covers(s.mapID, s.at) || !k.deep() && !k.within(s.mapID, s.at, squadReach/2) {
				continue
			}
			for _, at := range s.floor {
				part := s.herd() / float64(len(s.floor))
				if total += part; !seen(s.mapID, at) {
					hidden += part
				}
			}
		}
		if total > 0 {
			share[i] = 1 - hidden/total
		}
	}
	return share
}

// herd 是這一區平均一共有幾隻怪物。
func (s spot) herd() (count float64) {
	for _, h := range s.herds {
		count += h.count
	}
	return count
}

// crammed 判斷 name 該不該把第 i 個基地的位子讓出來：位子收回以後，住的人還太多，而且他回到集合的村莊了。
// 隊員跟著隊長，不自己先走，不然每一隊都會缺人。呼叫端要持有 mu。
func (c *crew) crammed(name string, i int, lodged []int) bool {
	me := c.posts[name]
	_, follows := c.squads[name]
	return camps[i].deep() && !follows && lodged[i] > c.seats.at(i) && camps[i].within(me.mapID, me.at, townNear)
}
