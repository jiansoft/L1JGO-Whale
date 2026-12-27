package main

import (
	"slices"
	"time"
)

// 有些地監每天每個人只能待兩小時，用完以後一進去就被送到村莊，隔天才能再去。

const (
	eventMapTimer = 153 // 限時地圖還剩幾秒；待在裡面時每秒送一次

	tripRation = 15 * time.Minute // 剩不到這麼久就不出發：路上要走十分鐘左右
	lastRation = time.Minute      // 已經在裡面的，剩這麼久才離開
)

// timedMaps 是哪些地圖共用同一份時間，和伺服器的 mapTimerGroups 相同；沒有限時的不在裡面。
var timedMaps = func() map[int16]int {
	groups := map[int16]int{301: 5}
	for group, spans := range map[int][][2]int16{
		1: {{30, 33}, {35, 36}},
		2: {{7, 13}},
		3: {{53, 56}},
		4: {{75, 82}},
		5: {{101, 200}},
		6: {{307, 309}, {450, 450}},
	} {
		for _, s := range spans {
			for id := s[0]; id <= s[1]; id++ {
				groups[id] = group
			}
		}
	}
	return groups
}()

// ration 是一組限時地圖今天還剩多少時間。
type ration struct {
	left time.Duration
	day  int // 哪一天看到的；換日就重新計算
}

// onMapTimer 記下現在這張地圖還剩多久。倒下時伺服器也會送 0 來清掉畫面上的倒數，不是真的用完；
// 真的用完時，是一進來就收到 0。
func (b *companion) onMapTimer(left time.Duration, now time.Time) {
	group, first := timedMaps[b.mapID], !b.clocked
	b.clocked = true
	if group == 0 || left == 0 && !first {
		return
	}
	if b.rations == nil {
		b.rations = map[int]ration{}
	}
	b.rations[group] = ration{left, now.YearDay()}
}

// spent 是今天時間不夠、不該再去的限時地圖組別。
func (b *companion) spent(now time.Time) []int {
	var groups []int
	for group, r := range b.rations {
		least := tripRation
		if timedMaps[b.mapID] == group {
			least = lastRation
		}
		if r.day == now.YearDay() && r.left < least {
			groups = append(groups, group)
		}
	}
	return groups
}

// closed 判斷 mapID 是不是今天時間不夠、不該進去的地圖；已經在裡面的還可以走來走去。
func (b *companion) closed(mapID int16, now time.Time) bool {
	group := timedMaps[mapID]
	return group != 0 && group != timedMaps[b.mapID] && slices.Contains(b.spent(now), group)
}
