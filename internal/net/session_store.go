package net

// SessionStore 管理伺服器所有活躍連線。
// 僅由遊戲主迴圈單一 goroutine 存取（Phase 0 與 Phase 4），因此不需要互斥鎖。
type SessionStore struct {
	sessions map[uint64]*Session
}

// NewSessionStore 建立空的連線儲存庫。
func NewSessionStore() *SessionStore {
	return &SessionStore{sessions: make(map[uint64]*Session)}
}

// Add 加入一條新連線。
func (ss *SessionStore) Add(s *Session) { ss.sessions[s.ID] = s }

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

// Raw 回傳底層 map 供遊戲主迴圈直接走訪（Go map 在 range 走訪期間執行 delete 為安全操作）。
func (ss *SessionStore) Raw() map[uint64]*Session {
	return ss.sessions
}
