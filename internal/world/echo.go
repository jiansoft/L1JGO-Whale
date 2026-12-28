package world

import (
	"cmp"
	"slices"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/parallel"
)

// ============================================================
// 走路、轉向是最多的封包，每一個都要給畫面內的每一個人。擠在一起的人變兩倍，要送的就變四倍。
// 所以主迴圈只把動作記在地圖的格子上，要送出之前才由幾個核心一起分給附近的人；
// 每個人在自己換位置之前先拿到目前為止的，收到的內容與順序和當時馬上送一樣。
// ============================================================

// echo 是一個人的動作。
type echo struct {
	net.Late
	x, y   int32
	showID int32
	from   uint64 // 做動作的人的 SessionID
	hidden bool   // 隱身，只有 seer 看得到
	gm     bool
}

// echoShare 是每一份幾個人。
const echoShare = 100

// Echo 把 p 在目前位置做的動作送給畫面內看得到 p 的其他玩家。
func (s *State) Echo(p *PlayerInfo, data []byte) {
	c := s.aoi.cells[cellAt(p.X, p.Y, p.MapID)]
	if c == nil || c.near <= 1 {
		return // 附近只有自己
	}
	s.echoed++
	if len(c.echoes) == 0 {
		s.noisy = append(s.noisy, c)
	}
	c.echoes = append(c.echoes, echo{Late: net.Late{At: s.echoed, Data: data}, x: p.X, y: p.Y, showID: p.ShowID, from: p.SessionID, hidden: p.Invisible, gm: p.IsGM()})
}

// hear 把 p 還沒拿到的動作放進 p 的連線；buf 是暫存空間，回傳來給下一個人用。
func (s *State) hear(p *PlayerInfo, buf []net.Late) []net.Late {
	if p.heard == s.echoed {
		return buf
	}
	buf = buf[:0]
	cells, _ := s.aoi.around(p.X, p.Y, p.MapID)
	sorted := true
	for _, c := range cells {
		if c == nil {
			continue
		}
		first, _ := slices.BinarySearchFunc(c.echoes, p.heard+1, func(e echo, at uint64) int { return cmp.Compare(e.At, at) })
		for i := first; i < len(c.echoes); i++ {
			e := &c.echoes[i]
			if e.from == p.SessionID || e.showID != p.ShowID || !inView(p.X, p.Y, e.x, e.y) || e.hidden && (!p.FindInvis || e.gm) {
				continue
			}
			sorted = sorted && (len(buf) == 0 || buf[len(buf)-1].At < e.At)
			buf = append(buf, e.Late)
		}
	}
	if !sorted {
		slices.SortFunc(buf, func(a, b net.Late) int { return cmp.Compare(a.At, b.At) })
	}
	p.heard = s.echoed
	p.Session.Insert(buf)
	return buf
}

// catchUp 讓一個人馬上拿到目前為止的動作；換位置、離開世界或送出封包之前都要做。
func (s *State) catchUp(p *PlayerInfo) {
	if p.heard != s.echoed && p.Session != nil { // 分給幾個核心送出時大家都拿過了，不會同時改到 late
		s.late = s.hear(p, s.late)
	}
}

// DeliverEchoes 把記下來的動作分給每一個人並送出去，送出所有連線的封包之前呼叫。
// 分好就直接送，不排進待送名單：幾個核心一起搶那份名單的鎖，比分送本身還久。
func (s *State) DeliverEchoes() {
	if len(s.noisy) == 0 {
		return
	}
	parallel.Do(len(s.roster), echoShare, func(worker, _, from, to int) {
		buf := s.lates[worker] // 用自己的變數，每個人都寫回去的話幾個核心會互相搶
		for _, p := range s.roster[from:to] {
			if p.Session == nil {
				continue
			}
			buf = s.hear(p, buf)
			p.Session.FlushOutput()
		}
		s.lates[worker] = buf
	})
	for _, c := range s.noisy {
		clear(c.echoes) // 不要留著封包
		c.echoes = c.echoes[:0]
	}
	clear(s.noisy)
	s.noisy = s.noisy[:0]
	for i := range s.lates {
		clear(s.lates[i][:cap(s.lates[i])])
	}
}

// enroll 把 p 加入名單；從現在起的動作才會收到。
func (s *State) enroll(p *PlayerInfo) {
	p.slot = len(s.roster)
	s.roster = append(s.roster, p)
	p.heard = s.echoed
	if p.Session != nil {
		p.Session.Follow(&s.echoed, func() { s.catchUp(p) })
	}
}

// dismiss 把 p 從名單拿掉，離開之前的動作還是會送到。
func (s *State) dismiss(p *PlayerInfo) {
	if p.slot >= len(s.roster) || s.roster[p.slot] != p {
		return
	}
	if p.Session != nil {
		p.Session.FlushOutput() // 會先拿到離開之前的
		p.Session.Follow(nil, nil)
	}
	last := len(s.roster) - 1
	s.roster[p.slot] = s.roster[last]
	s.roster[p.slot].slot = p.slot
	s.roster[last] = nil
	s.roster = s.roster[:last]
}
