package world

import "time"

// ActionGate 以累積額度限制動作的平均頻率，零值即可使用。
// 只看相鄰兩個封包的間隔會誤判：網路卡頓後，正常玩家的封包會擠在一起到達。
type ActionGate struct {
	next     time.Time // 已放行的動作全部照理論間隔做完的時間
	window   time.Time // 目前這一分鐘統計的起點
	exceeded int       // 這一分鐘內超過的次數
}

// Allow 回報 now 這一刻的動作是否在額度內。停手期間最多累積 burst 的額度；被拒絕的動作不佔額度。
func (g *ActionGate) Allow(now time.Time, interval, burst time.Duration) bool {
	next := g.next
	if next.Before(now) {
		next = now
	}
	if next.Sub(now) > burst {
		return false
	}
	g.next = next.Add(interval)
	return true
}

// Exceed 記一次超過，回傳這一分鐘內的次數；只有第 10、100、1000 次時 report 為 true，避免洗版。
func (g *ActionGate) Exceed(now time.Time) (count int, report bool) {
	if now.Sub(g.window) >= time.Minute {
		g.window, g.exceeded = now, 0
	}
	g.exceeded++
	return g.exceeded, g.exceeded == 10 || g.exceeded == 100 || g.exceeded == 1000
}
