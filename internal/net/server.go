package net

import (
	"net"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
)

// sessionEventQueueSize 為新連線與斷線通知佇列容量，足以吸收單一遊戲 tick 內的瞬間大量登入或斷線事件。
const sessionEventQueueSize = 256

// 接受連線失敗時的等待時間：由 minAcceptDelay 起逐次加倍，最長 maxAcceptDelay。
const (
	minAcceptDelay = 5 * time.Millisecond
	maxAcceptDelay = time.Second
)

// Server 負責監聽 TCP 連線並建立 Session。
// 新建立與已斷開的連線皆透過非阻塞 channel 交由遊戲主迴圈（InputSystem）統一納管，確保主迴圈無鎖化。
type Server struct {
	listener  net.Listener
	nextID    atomic.Uint64
	newConns  chan *Session
	deadCh    chan uint64 // 已斷線的 Session ID 佇列
	inSize    int
	outSize   int
	pktPerSec int
	log       *zap.Logger
	closeCh   chan struct{}

	writeTimeout time.Duration
	loginTimeout time.Duration
}

// NewServer 建立並綁定 TCP 監聽伺服器。
func NewServer(bindAddr string, inSize, outSize, pktPerSec int, log *zap.Logger) (*Server, error) {
	ln, err := net.Listen("tcp", bindAddr)
	if err != nil {
		return nil, err
	}
	s := &Server{
		listener:  ln,
		newConns:  make(chan *Session, sessionEventQueueSize),
		deadCh:    make(chan uint64, sessionEventQueueSize),
		inSize:    inSize,
		outSize:   outSize,
		pktPerSec: pktPerSec,
		log:       log,
		closeCh:   make(chan struct{}),

		writeTimeout: defaultWriteTimeout,
	}
	return s, nil
}

// SetTimeouts 設定單次寫入期限與連線後必須登入的期限，須在 AcceptLoop 之前呼叫。
// write 不大於 0 時維持預設值；login 不大於 0 代表不限制。
func (s *Server) SetTimeouts(write, login time.Duration) {
	if write > 0 {
		s.writeTimeout = write
	}
	s.loginTimeout = login
}

// AcceptLoop 於獨立 goroutine 持續接受新連線、完成初始握手封包發送，並將 Session 推入 newConns。
func (s *Server) AcceptLoop() {
	var delay time.Duration
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			select {
			case <-s.closeCh:
				return // 伺服器正常關閉中
			default:
			}
			// 檔案控制代碼用盡這類錯誤會持續一段時間，逐次加長等待，避免空轉洗版。
			delay = min(max(delay*2, minAcceptDelay), maxAcceptDelay)
			s.log.Error("連線接受失敗", zap.Error(err), zap.Duration("retry_in", delay))
			select {
			case <-time.After(delay):
			case <-s.closeCh:
				return
			}
			continue
		}
		delay = 0

		// 關閉 Nagle 演算法以降低小封包（移動、戰鬥）傳送延遲；
		// 同時啟用 TCP KeepAlive，避免客戶端網路異常斷開（無 FIN/RST）時造成 readLoop 永久阻塞洩漏。
		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.SetNoDelay(true)
			_ = tc.SetKeepAlive(true)
			_ = tc.SetKeepAlivePeriod(2 * time.Minute)
		}

		id := s.nextID.Add(1)
		sess := NewSession(conn, id, s.inSize, s.outSize, s.pktPerSec, s.log)
		sess.writeTimeout, sess.loginTimeout = s.writeTimeout, s.loginTimeout
		sess.Start()

		s.log.Info("玩家連線", zap.Uint64("session", id), zap.String("ip", sess.IP))

		select {
		case s.newConns <- sess:
		default:
			s.log.Warn("連線佇列已滿，拒絕新連線", zap.Uint64("session", id))
			sess.Close()
		}
	}
}

// NewSessions 回傳新連線通知 channel（唯讀，由 InputSystem 消費）。
func (s *Server) NewSessions() <-chan *Session {
	return s.newConns
}

// NotifyDead 非阻塞回報已斷開的 Session ID 給遊戲主迴圈。
func (s *Server) NotifyDead(sessionID uint64) {
	select {
	case s.deadCh <- sessionID:
	default:
	}
}

// DeadSessions 回傳斷線 Session ID channel（唯讀，由 InputSystem 消費）。
func (s *Server) DeadSessions() <-chan uint64 {
	return s.deadCh
}

// Shutdown 停止接受新連線並關閉監聽埠。
func (s *Server) Shutdown() {
	close(s.closeCh)
	s.listener.Close()
}

// Addr 回傳伺服器目前監聽的網路位址。
func (s *Server) Addr() net.Addr {
	return s.listener.Addr()
}
