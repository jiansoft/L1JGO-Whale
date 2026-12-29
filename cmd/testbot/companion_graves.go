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
//
// 沒有人倒下也不代表走得到：隊長被圍住就用卷軸回村，隊伍一路走一路散。連續好幾隊都沒走到的地方也先不去，
// 等大家練強了再試；只要有一隊走到，就重新算。
// ============================================================

const (
	graveFor    = time.Hour     // 多久以內倒下的才算
	graveBan    = 6 * time.Hour // 太危險的地監多久不去
	strayMost   = 4             // 連續幾隊走不到，就先不去
	strayBan    = 2 * time.Hour // 走不到的地方多久不去
	strongGrave = 3             // 高手倒下一次要練兩天才補得回來，一小時倒下這麼多次就先不去
)

// graves 是各個地監的隊伍倒下的紀錄。
type graves struct {
	fallen map[int][]time.Time // 基地 → 最近每一次倒下的時間
	until  map[int]time.Time   // 基地 → 到什麼時候才再去
	lost   map[int]int         // 基地 → 連續幾隊沒有走到
}

// bury 記下要去第 i 個基地的人倒下了一次；倒下的次數和位子 seats 一樣多就先不去，回傳是不是剛決定的。
func (g *graves) bury(i, seats int, now time.Time) bool {
	if g.fallen == nil {
		g.fallen = map[int][]time.Time{}
	}
	recent := slices.DeleteFunc(g.fallen[i], func(at time.Time) bool { return now.Sub(at) >= graveFor })
	g.fallen[i] = append(recent, now)
	if len(g.fallen[i]) < seats || g.shuns(i, now) {
		return false
	}
	delete(g.fallen, i) // 下次去的時候重新算
	g.ban(i, now.Add(graveBan))
	return true
}

// lose 記下一隊沒有走到第 i 個基地；連續太多隊走不到就先不去，回傳是不是剛決定的。
func (g *graves) lose(i int, now time.Time) bool {
	if g.lost == nil {
		g.lost = map[int]int{}
	}
	if g.lost[i]++; g.lost[i] < strayMost || g.shuns(i, now) {
		return false
	}
	g.lost[i] = strayMost - 1 // 下次再去，只要一隊走不到就知道還不行
	g.ban(i, now.Add(strayBan))
	return true
}

// ban 讓大家到 until 為止都不去第 i 個基地。
func (g *graves) ban(i int, until time.Time) {
	if g.until == nil {
		g.until = map[int]time.Time{}
	}
	g.until[i] = until
}

// shuns 判斷第 i 個基地現在是不是太危險，大家都不去。
func (g *graves) shuns(i int, now time.Time) bool { return now.Before(g.until[i]) }

// buried 在倒下時把隊伍交給還在原地的人；出征途中倒下的，還要讓大家知道那裡有多危險。
func (b *companion) buried(now time.Time) {
	b.crew.mu.Lock()
	defer b.crew.mu.Unlock()
	b.crew.bequeath(b.charName, now)
	if !b.delving || !camps[b.camp].deep() {
		return
	}
	most := b.crew.seats.at(b.camp)
	if camps[b.camp].from >= strongFrom {
		most = strongGrave
	}
	if b.crew.graves.bury(b.camp, most, now) {
		fmt.Printf("☠ %s 去%s的隊伍一小時倒下 %d 次，先不去了\n", now.Format(time.TimeOnly), b.crew.pitName(b.camp), most)
	}
}

// pitName 是第 i 個基地練功的地方叫什麼。
func (c *crew) pitName(i int) string {
	return cmp.Or(camps[i].title, c.book.mapNames[camps[i].field.mapID])
}

// ---------- 走到了沒有 ----------

// logTrek 記下自己帶的隊伍出發了、走到了，還是路上就散了；was 是剛剛是不是還在出征。
func (b *companion) logTrek(was bool, now time.Time) {
	switch {
	case b.delving && !was:
		b.arrived = false
		b.crew.embark(b.charName, b.camp)
	case b.delving && !b.arrived && camps[b.camp].covers(b.mapID, b.at):
		b.arrived = true
		b.crew.arrive(b.charName)
	case was && !b.delving:
		b.crew.scatter(b.charName, now)
	}
}

// embark 記下 name 帶隊出發，要去第 i 個基地。
func (c *crew) embark(name string, i int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.treks == nil {
		c.treks = map[string]int{}
	}
	c.treks[name] = i
}

// arrive 記下 name 帶的隊伍走到了。
func (c *crew) arrive(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if i, out := c.treks[name]; out {
		delete(c.graves.lost, i)
		delete(c.treks, name)
	}
}

// scatter 記下 name 帶的隊伍結束了；還沒走到的話，那裡可能去不了。
func (c *crew) scatter(name string, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	i, out := c.treks[name]
	if !out {
		return
	}
	delete(c.treks, name)
	if c.peopled(i) {
		delete(c.graves.lost, i)
		return
	}
	if c.graves.lose(i, now) {
		fmt.Printf("⛏ %s 去%s的隊伍連續 %d 隊走不到，先不去了\n", now.Format(time.TimeOnly), c.pitName(i), strayMost)
	}
}

// peopled 判斷現在有沒有人在第 i 個基地練功的地方。走到的隊伍會在裡面待很久，只有走不到的會一直重算；
// 不看這個的話，兩百多個人正練得好好的地方，連續四隊走不到就沒有人再去了。呼叫端要持有 mu。
func (c *crew) peopled(i int) bool {
	for who, p := range c.posts {
		if p.delving && p.camp == i && c.lives(who) && camps[i].covers(p.mapID, p.at) {
			return true
		}
	}
	return false
}

// relay 在換隊長時，把還沒走到的那趟算在新隊長頭上。呼叫端要持有 mu。
func (c *crew) relay(from, to string) {
	if i, out := c.treks[from]; out {
		delete(c.treks, from)
		c.treks[to] = i
	}
}
