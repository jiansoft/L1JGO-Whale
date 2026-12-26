package net

import (
	"runtime"
	"sync"
	"time"
)

// readyList 是等主迴圈處理的連線：收到封包或已經斷線。幾千條連線裡，每次輪詢只有幾條有事，不用全部看一遍。
type readyList struct {
	mu   sync.Mutex
	list []*Session
}

func (r *readyList) push(s *Session) {
	r.mu.Lock()
	r.list = append(r.list, s)
	r.mu.Unlock()
}

// SessionStore 管理伺服器所有活躍連線。
// 僅由遊戲主迴圈單一 goroutine 存取（Phase 0 與 Phase 4），因此不需要互斥鎖。
type SessionStore struct {
	sessions map[uint64]*Session
	due      []*Session // FlushAll 重複使用
	ready    readyList
	woken    []*Session // Ready 重複使用

	FlushedAt time.Time // 上次 FlushAll 的時間
}

// NewSessionStore 建立空的連線儲存庫。
func NewSessionStore() *SessionStore {
	return &SessionStore{sessions: make(map[uint64]*Session)}
}

// Add 加入一條新連線。加入之前就收到的封包，下一次輪詢會處理。
func (ss *SessionStore) Add(s *Session) {
	ss.sessions[s.ID] = s
	s.ready.Store(&ss.ready)
	s.wake()
}

// Ready 取出有事要處理的連線；沒處理完的要再 Again。回傳的內容到下一次呼叫 Ready 為止有效。
func (ss *SessionStore) Ready() []*Session {
	clear(ss.woken) // 不要留著已經離線的人
	ss.ready.mu.Lock()
	ss.woken, ss.ready.list = ss.ready.list, ss.woken[:0]
	ss.ready.mu.Unlock()
	for _, s := range ss.woken {
		s.waiting.Store(false) // 先放下再處理，處理途中收到的封包才會再排一次
	}
	return ss.woken
}

// Again 讓這條連線下一次輪詢時再處理一次。
func (ss *SessionStore) Again(s *Session) { s.wake() }

// Remove 依 Session ID 移除連線。
func (ss *SessionStore) Remove(id uint64) { delete(ss.sessions, id) }

// Get 依 Session ID 查詢連線（不存在時回傳 nil）。
func (ss *SessionStore) Get(id uint64) *Session { return ss.sessions[id] }

// Len 回傳目前活躍中的連線總數。
func (ss *SessionStore) Len() int { return len(ss.sessions) }

// ForEach 走訪所有活躍連線；走訪期間於回呼內呼叫 Session.Close() 為安全操作。
func (ss *SessionStore) ForEach(fn func(*Session)) {
	for _, s := range ss.sessions {
		fn(s)
	}
}

// flushShare 是每一份至少幾條連線；連線不多時一個人送就好。
const flushShare = 200

// FlushAll 送出每條連線暫存的封包。連線很多時分給幾個核心一起做，每條連線互不相干；全部送完才回傳。
func (ss *SessionStore) FlushAll() {
	ss.FlushedAt = time.Now()
	for _, s := range ss.sessions {
		if len(s.outBuf) > 0 {
			ss.due = append(ss.due, s)
		}
	}
	workers := max(1, min(runtime.GOMAXPROCS(0), len(ss.due)/flushShare))
	flush := func(from int) {
		for i := from; i < len(ss.due); i += workers {
			ss.due[i].FlushOutput()
		}
	}
	var wg sync.WaitGroup
	for i := 1; i < workers; i++ {
		wg.Go(func() { flush(i) })
	}
	flush(0)
	wg.Wait()
	clear(ss.due) // 不要留著已經離線的人
	ss.due = ss.due[:0]
}

// Raw 回傳底層 map 供遊戲主迴圈直接走訪（Go map 在 range 走訪期間執行 delete 為安全操作）。
func (ss *SessionStore) Raw() map[uint64]*Session {
	return ss.sessions
}
