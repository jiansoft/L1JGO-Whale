package net

import "slices"

// Late 是先記下來、之後才分給每條連線的封包。
type Late struct {
	At   uint64 // 第幾個被記下來的，從 1 開始
	Data []byte
}

// mark 記著 outBuf 從第 from 個開始的封包，是在第 at 個 Late 記下來之後才送的。
type mark struct {
	at   uint64
	from int
}

// Follow 讓這條連線記住每個封包是在第幾個 Late 之後送的，之後 Insert 才知道要放在哪裡。
// clock 是目前記到第幾個；catchUp 在送出封包之前呼叫，讓世界把還沒給的補上。兩個都給 nil 就是不再補。
func (s *Session) Follow(clock *uint64, catchUp func()) {
	s.clock, s.catchUp = clock, catchUp
	s.marks, s.markedAt = s.marks[:0], 0
}

// Replied 回報有沒有給他本人的封包還沒送出；只有 Insert 放進來的不算，那些不急。
func (s *Session) Replied() bool { return s.queued }

// Insert 把 late（依 At 由小到大）放進還沒送出的封包裡，順序和當時就送完全一樣。
// late 必須包含這條連線到目前為止該收到的全部，之後只能再放更新的。不會排進待送名單，呼叫的人要記得 FlushOutput。
func (s *Session) Insert(late []Late) {
	if len(late) == 0 || s.closed.Load() {
		return
	}
	end, n := len(s.outBuf), len(late)
	s.outBuf = slices.Grow(s.outBuf, n)[:end+n]
	// 由後往前搬，不用另外配置
	for i := len(s.marks); n > 0; i-- {
		m := mark{}
		if i > 0 {
			m = s.marks[i-1]
		}
		for n > 0 && late[n-1].At > m.at {
			n--
			s.outBuf[end+n] = late[n].Data
		}
		copy(s.outBuf[m.from+n:], s.outBuf[m.from:end])
		end = m.from
	}
	s.marks, s.markedAt = s.marks[:0], 0
}
