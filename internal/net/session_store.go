package net

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/l1jgo/server/internal/parallel"
)

// sessionList 是等主迴圈處理的連線。幾千條連線裡每次只有一部分有事，不用全部看一遍。
type sessionList struct {
	mu   sync.Mutex
	list []*Session
}

func (r *sessionList) push(s *Session) {
	r.mu.Lock()
	r.list = append(r.list, s)
	r.mu.Unlock()
}

// SessionStore 管理伺服器所有活躍連線。
// 僅由遊戲主迴圈單一 goroutine 存取（Phase 0 與 Phase 5），因此不需要互斥鎖。
type SessionStore struct {
	sessions map[uint64]*Session
	due      sessionList // 有封包要送的連線，Send 時排進來，每條只排一次；更新畫面時好幾個 goroutine 會一起排
	ready    sessionList // 收到封包或已經斷線的連線
	woken    []*Session  // Ready 重複使用

	Gather    func()    // FlushAll 之前呼叫，把還沒分給大家的封包分好；沒有時是 nil
	FlushedAt time.Time // 上次 FlushAll 的時間
}

// NewSessionStore 建立空的連線儲存庫。
func NewSessionStore() *SessionStore {
	return &SessionStore{sessions: make(map[uint64]*Session)}
}

// Add 加入一條新連線。加入之前就收到的封包，下一次輪詢會處理。
func (ss *SessionStore) Add(s *Session) {
	ss.sessions[s.ID] = s
	if s.store = ss; len(s.outBuf) > 0 {
		s.queue()
	}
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

// flushShare 是每一份幾條連線；連線不多時一個人送就好。
const flushShare = 100

// FlushAll 送出每條連線暫存的封包；佇列放不下的留到下一次。
// 連線很多時分給幾個核心一起做，每條連線互不相干；全部送完才回傳。
func (ss *SessionStore) FlushAll() {
	ss.FlushedAt = time.Now()
	if ss.Gather != nil {
		ss.Gather()
	}
	var left atomic.Bool
	due := ss.due.list // 這段時間沒有人會 Send
	parallel.Do(len(due), flushShare, func(_, _, from, to int) {
		for _, s := range due[from:to] {
			s.FlushOutput()
			if s.queued = len(s.outBuf) > 0; s.queued {
				left.Store(true)
			}
		}
	})
	kept := due[:0]
	if left.Load() { // 很少發生，不用每次都再看一遍所有連線
		for _, s := range due {
			if s.queued {
				kept = append(kept, s)
			}
		}
	}
	clear(due[len(kept):]) // 不要留著已經離線的人
	ss.due.list = kept
}

// Raw 回傳底層 map 供遊戲主迴圈直接走訪（Go map 在 range 走訪期間執行 delete 為安全操作）。
func (ss *SessionStore) Raw() map[uint64]*Session {
	return ss.sessions
}
