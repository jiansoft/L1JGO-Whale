package main

import (
	"cmp"
	"fmt"
	"slices"
	"time"
)

// ============================================================
// 有些地監從怪物的等級看不出來有多危險：12 級的小怪也可能丟石頭一次打掉六十幾點血，誰去都倒下。
// 所以記著每個地監的隊伍倒下幾次，一小時內倒下的人次到了名額那麼多，就大家都先不去，過一陣子再試。
// 路過別的樓層倒下的，也算在要去的那一層：走不到和打不過一樣，都不該再派人去。
// ============================================================

const (
	graveFor = time.Hour     // 多久以內倒下的才算
	graveBan = 6 * time.Hour // 太危險的地監多久不去
)

// graves 是各個地監的隊伍倒下的紀錄。
type graves struct {
	fallen map[int][]time.Time // 基地 → 最近每一次倒下的時間
	until  map[int]time.Time   // 基地 → 到什麼時候才再去
}

// bury 記下要去第 i 個基地的人倒下了一次；倒下太多次就先不去，回傳是不是剛決定的。
func (g *graves) bury(i int, now time.Time) bool {
	if g.fallen == nil {
		g.fallen, g.until = map[int][]time.Time{}, map[int]time.Time{}
	}
	recent := slices.DeleteFunc(g.fallen[i], func(at time.Time) bool { return now.Sub(at) >= graveFor })
	g.fallen[i] = append(recent, now)
	if len(g.fallen[i]) < camps[i].room || g.shuns(i, now) {
		return false
	}
	delete(g.fallen, i) // 下次去的時候重新算
	g.until[i] = now.Add(graveBan)
	return true
}

// shuns 判斷第 i 個基地現在是不是太危險，大家都不去。
func (g *graves) shuns(i int, now time.Time) bool { return now.Before(g.until[i]) }

// buried 在出征途中倒下時，讓大家知道那裡有多危險。
func (b *companion) buried(now time.Time) {
	home := camps[b.camp]
	if !b.delving || !home.deep() {
		return
	}
	b.crew.mu.Lock()
	defer b.crew.mu.Unlock()
	b.crew.bequeath(b.charName, now)
	if b.crew.graves.bury(b.camp, now) {
		fmt.Printf("☠ %s 去%s的隊伍一小時倒下 %d 次，先不去了\n", now.Format(time.TimeOnly), cmp.Or(home.title, b.crew.book.mapNames[home.field.mapID]), home.room)
	}
}
