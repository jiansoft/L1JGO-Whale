package net

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/l1jgo/server/internal/guard"
	"github.com/l1jgo/server/internal/net/packet"
	"go.uber.org/zap"
)

// firstPacket 為天堂 3.80C 台版連線握手的固定常數尾端位元組。
var firstPacket = [11]byte{
	0x9d, 0xd1, 0xd6, 0x7a, 0xf4,
	0x62, 0xe7, 0xa0, 0x66, 0x02,
	0xfa,
}

// bufioReaderPool 池化每條連線 readLoop 使用的 4KB 緩衝讀取器，避免頻繁建立與釋放連線時重複配置記憶體。
var bufioReaderPool = sync.Pool{
	New: func() any { return bufio.NewReaderSize(nil, 4096) },
}

// Session 代表單一客戶端 TCP 連線。
// 網路收發各自在獨立的 readLoop / writeLoop goroutine 執行，遊戲狀態與輸出暫存（outBuf）僅由遊戲主迴圈存取。
type Session struct {
	// 主迴圈送封包時每次都要碰的放在一起，和 readLoop、writeLoop 會寫的欄位隔開，不然幾個核心會一直互相搶同一條快取線。
	outBuf   [][]byte    // 主迴圈當前 tick 暫存的待發封包（僅主迴圈存取，無須加鎖）
	closed   atomic.Bool // 幾乎只讀
	queued   bool        // 已經在 store 的待送名單裡（存取方式同 outBuf）
	store    *SessionStore
	clock    *uint64 // 見 Follow
	markedAt uint64  // 最後一個 mark 的 at
	marks    []mark
	catchUp  func()
	_        [64]byte

	ID   uint64
	conn net.Conn

	cipher *Cipher
	state  atomic.Int32 // 以原子整數儲存 packet.SessionState，供主迴圈與 I/O 安全讀寫

	InQueue  chan []byte // 已解密的輸入封包佇列；主迴圈取出後交由 DispatchInput 處理並歸還物件池
	OutQueue chan []byte // 待加密送出的封包佇列；由 writeLoop 單一消費者讀取

	IP          string
	AccountName string
	CharName    string

	Held       bool      // 正在背景讀角色資料，讀好之前送來的封包先留在佇列裡（僅主迴圈存取）
	LastActive time.Time // 最後一次操作的時間（僅主迴圈存取），閒置斷線用

	ready   atomic.Pointer[sessionList] // 有事要主迴圈處理時排進這裡；加入 SessionStore 之後才有
	waiting atomic.Bool                 // 已經在 ready 裡，不用再排一次

	writeBuf []byte // writeLoop 專用的批次合併寫入緩衝區，僅在同步 Write 返回後重用

	closeCh   chan struct{}
	closeOnce sync.Once
	drain     bool     // 關閉時由 writeLoop 送完佇列再斷線；在 closeCh 關閉前寫入，之後唯讀
	rest      [][]byte // 關閉時佇列放不下的封包，接在佇列後面送；和 drain 一起寫入

	writeTimeout time.Duration // 單次寫入期限
	loginTimeout time.Duration // 連線後必須登入的期限（0 代表不限制）

	// 每秒封包速率限制器（僅由 readLoop 單一 goroutine 存取，無須加鎖）
	pktPerSec  int   // 每秒允許的最大封包數（0 代表不限制）
	pktCount   int   // 當前秒內已收到的封包數
	pktResetAt int64 // 上次重置計數的 Unix 秒數

	log *zap.Logger
}

// NewSession 建立新的連線工作階段，初始狀態為 StateHandshake。
func NewSession(conn net.Conn, id uint64, inSize, outSize, pktPerSec int, log *zap.Logger) *Session {
	var ip string
	if addr := conn.RemoteAddr(); addr != nil {
		ip = addr.String()
	}
	s := &Session{
		ID:        id,
		conn:      conn,
		InQueue:   make(chan []byte, inSize),
		OutQueue:  make(chan []byte, outSize),
		IP:        ip,
		closeCh:   make(chan struct{}),
		pktPerSec: pktPerSec,
		log:       log.With(zap.Uint64("session", id)),

		writeTimeout: defaultWriteTimeout,
	}
	s.state.Store(int32(packet.StateHandshake))
	return s
}

// RemoteIP 回傳不含埠號的來源 IP。
func (s *Session) RemoteIP() string { return hostOf(s.IP) }

// State 回傳連線目前的協定階段狀態。
func (s *Session) State() packet.SessionState {
	return packet.SessionState(s.state.Load())
}

// SetState 更新連線目前的協定階段狀態；登入成功後解除登入期限。
func (s *Session) SetState(st packet.SessionState) {
	s.state.Store(int32(st))
	if st == packet.StateAuthenticated && s.loginTimeout > 0 {
		_ = s.conn.SetReadDeadline(time.Time{})
	}
}

// Start 送出明文初始握手封包、以隨機 seed 初始化滾動加解密器，並啟動讀寫背景 goroutine。
func (s *Session) Start() {
	seed := rand.Int32N(0x7FFFFFFE) + 1 // 產生正整數非零 seed

	// 組裝明文初始握手封包（於 writeLoop 啟動前直接寫入，不經滾動加密）：
	// [2B LE length=18][1B opcode=150][4B LE seed][11B firstPacket]
	var buf [18]byte
	binary.LittleEndian.PutUint16(buf[0:2], 18)
	buf[2] = packet.S_OPCODE_INITPACKET
	binary.LittleEndian.PutUint32(buf[3:7], uint32(seed))
	copy(buf[7:18], firstPacket[:])

	if _, err := s.conn.Write(buf[:]); err != nil {
		s.log.Error("初始封包發送失敗", zap.Error(err))
		s.Close()
		return
	}

	s.cipher = NewCipher(seed)

	// 期限內沒有登入就由 readLoop 的讀取逾時斷線，避免只連線不登入的人佔住資源。
	if s.loginTimeout > 0 {
		_ = s.conn.SetReadDeadline(time.Now().Add(s.loginTimeout))
	}

	// 兩個迴圈結束時都會關閉連線，所以異常只會讓這一條連線斷線。
	go guard.Run(s.log, "讀取連線", s.readLoop)
	go guard.Run(s.log, "寫入連線", s.writeLoop)
}

// Send 將待發送封包暫存至本 tick 的輸出緩衝區（outBuf）。
// 實際推入 OutQueue 的動作由 InputSystem 與 OutputSystem 呼叫 FlushOutput 批次完成。
// 僅由遊戲主迴圈與它分出去的 goroutine 呼叫；同一條連線同時只會有一個在用，不同連線可以同時送。
func (s *Session) Send(data []byte) {
	if s.closed.Load() {
		return
	}
	if len(data) > maxPayloadBytes {
		// 長度欄位只有 2 bytes，硬送會溢位並讓之後的封包全部錯位；捨棄這一個，保住連線。
		s.log.Error("封包過長，已捨棄", zap.Uint8("opcode", data[0]), zap.Int("size", len(data)))
		return
	}
	if s.clock != nil && *s.clock != s.markedAt {
		s.markedAt = *s.clock
		s.marks = append(s.marks, mark{s.markedAt, len(s.outBuf)})
	}
	s.outBuf = append(s.outBuf, data)
	if !s.queued {
		s.queue()
	}
}

// queue 把這條連線排進待送名單；還沒加入 SessionStore 的，加入時再排。
func (s *Session) queue() {
	if s.store != nil {
		s.queued = true
		s.store.due.push(s)
	}
}

// maxBacklog 是 OutQueue 滿了以後，最多再替客戶端留幾倍佇列長度的封包。
// 走進上千人的畫面時，一圈就會產生比佇列還多的封包，那不是客戶端太慢。
const maxBacklog = 8

// FlushOutput 將 outBuf 中暫存的封包非阻塞推入 OutQueue 交由 writeLoop 加密傳送；放不下的照順序留到下一次。
// 累積超過 maxBacklog 才算客戶端接收過慢，主動斷線以保護伺服器記憶體。完全停住的連線由寫入期限處理。
func (s *Session) FlushOutput() {
	if s.catchUp != nil {
		s.catchUp()
	}
	s.marks, s.markedAt = s.marks[:0], 0 // 留到下一次的比之後的都早
	if len(s.outBuf) == 0 {
		return
	}
	if s.closed.Load() {
		clear(s.outBuf)
		s.outBuf = s.outBuf[:0]
		return
	}
	sent := 0
flush:
	for _, data := range s.outBuf {
		select {
		case s.OutQueue <- data:
			sent++
		default:
			break flush
		}
	}
	left := copy(s.outBuf, s.outBuf[sent:])
	if left > maxBacklog*cap(s.OutQueue) {
		s.log.Warn("累積太多還沒送出的封包，斷開慢速連線", zap.Int("packets", left))
		s.Close()
		left = 0
	}
	// 清空切片元素參照並保留底層陣列供下一 tick 重用，避免舊封包被底層陣列持續引用無法 GC。
	clear(s.outBuf[left:])
	s.outBuf = s.outBuf[:left]
	if left > 0 && !s.queued {
		s.queue()
	}
}

// Close 冪等地立即關閉連線、更新狀態並通知讀寫 goroutine 結束；尚未送出的封包會被丟棄。
// 要讓客戶端收到最後的訊息請用 CloseAfterFlush。
func (s *Session) Close() {
	s.closeOnce.Do(func() {
		s.markClosed()
		s.conn.Close()
	})
}

// CloseAfterFlush 送完目前暫存的封包才斷線，用於「先告知原因再斷線」。
// 呼叫後 IsClosed 立即為 true、不再接受新封包；實際斷線由 writeLoop 執行，最久等待寫入期限。
// 僅由遊戲主迴圈在 Start 之後呼叫。
func (s *Session) CloseAfterFlush() {
	s.FlushOutput()
	s.closeOnce.Do(func() {
		s.drain, s.rest, s.outBuf = true, s.outBuf, nil
		s.markClosed()
	})
}

func (s *Session) markClosed() {
	s.closed.Store(true)
	s.SetState(packet.StateDisconnecting)
	close(s.closeCh)
	s.wake()
}

// IsClosed 回傳連線是否已關閉。
func (s *Session) IsClosed() bool {
	return s.closed.Load()
}

// readLoop 於獨立 goroutine 持續讀取 TCP 訊框、解密並進行速率檢查後送入 InQueue。
func (s *Session) readLoop() {
	defer s.Close()

	// 同一連線必須沿用同一個 bufio.Reader 以保留預讀到的黏包資料；連線結束時清空參照並歸還物件池。
	reader := bufioReaderPool.Get().(*bufio.Reader)
	reader.Reset(s.conn)
	defer func() {
		reader.Reset(nil)
		bufioReaderPool.Put(reader)
	}()

	var header [2]byte
	for {
		if s.closed.Load() {
			return
		}

		payload, err := readFrame(reader, &header, true)
		if err != nil {
			if !s.closed.Load() {
				s.log.Debug("讀取錯誤", zap.Error(err))
			}
			return
		}

		decrypted := s.cipher.Decrypt(payload)

		// 每秒封包速率限制檢查
		if s.pktPerSec > 0 {
			now := time.Now().Unix()
			if now != s.pktResetAt {
				s.pktCount = 0
				s.pktResetAt = now
			}
			s.pktCount++
			if s.pktCount > s.pktPerSec {
				releaseInput(payload)
				s.log.Warn("封包速率超限，斷開連線", zap.Int("pps", s.pktCount))
				return
			}
		}

		if !s.Receive(decrypted) {
			releaseInput(payload)
			return
		}
	}
}

// Receive 把一個已解密的封包交給主迴圈處理，佇列滿了就等到有空間；連線關閉時回傳 false。
// 台版 3.80C 客戶端移動採用伺服器端追蹤座標，不可隨意丟棄 C_MOVE 封包否則會造成永久錯位；
// 由於每條連線有獨立 readLoop，在此阻塞只會對該客戶端自身產生 TCP 背壓，不影響其他玩家。
func (s *Session) Receive(data []byte) bool {
	select {
	case s.InQueue <- data:
		s.wake()
		return true
	case <-s.closeCh:
		return false
	}
}

// wake 讓主迴圈下一次輪詢時處理這條連線。
func (s *Session) wake() {
	if list := s.ready.Load(); list != nil && !s.waiting.Swap(true) {
		list.push(s)
	}
}

// DispatchInput 同步分派一筆來自 InQueue 的封包，並在處理完畢後自動將緩衝區歸還物件池。
// 注意：返回後呼叫端不得再持有或讀取 data（若需保留位元組請於 handler 內使用 Reader.ReadBytes）。
func (s *Session) DispatchInput(reg *packet.Registry, data []byte) error {
	defer releaseInput(data)
	return reg.Dispatch(s, s.State(), data)
}

// writeLoop 於獨立 goroutine 從 OutQueue 取出待發封包、批次加密並寫入 TCP。
// 每次喚醒僅合併當下已在佇列中的封包，避免高頻寫入時遲遲無法回到外層檢查關閉訊號。
func (s *Session) writeLoop() {
	defer func() {
		s.Close()
		s.conn.Close() // CloseAfterFlush 把斷線留到這裡；一般關閉時重複呼叫無害
	}()

	for {
		select {
		case data := <-s.OutQueue:
			if !s.writeBatch(data) {
				return
			}
		case <-s.closeCh:
			if s.drain {
				s.drainOutput()
			}
			return
		}
	}
}

// drainOutput 送完關閉前留下的封包；關閉後不會再有新的。
func (s *Session) drainOutput() {
	if len(s.OutQueue) > 0 && !s.writeBatch(<-s.OutQueue) {
		return
	}
	for _, data := range s.rest {
		if !s.writeBatch(data) {
			return
		}
	}
}

const (
	defaultWriteTimeout = 10 * time.Second

	minWriteBufBytes = 1024     // writeBuf 首次配置最小容量（1KB），避免初期小封包連續多次擴容拷貝
	maxBatchBytes    = 16 << 10 // 單次合併寫入上限（16KB），兼顧減少系統呼叫與每連線常駐記憶體上限
)

// writeBatch 將當前已排隊的封包依序加密並合併於同一緩衝區後一次寫出（vectored batching）。
// 若單一封包超過 maxBatchBytes 則獨立寫出，且不會長期留存超大緩衝區。
func (s *Session) writeBatch(first []byte) bool {
	batch := s.appendFrame(s.writeBuf[:0], first)
	// writeLoop 是 OutQueue 的唯一消費者，len(s.OutQueue) 可安全取得當下可立即合併的封包數量。
	for range len(s.OutQueue) {
		more := <-s.OutQueue
		if len(batch)+2+len(more) > maxBatchBytes {
			if !s.writeFrames(batch) {
				return false
			}
			batch = s.writeBuf[:0]
		}
		batch = s.appendFrame(batch, more)
	}
	return s.writeFrames(batch)
}

// writeFrames 設定寫入逾時並將合併後的加密訊框寫入底層 TCP 連線。
func (s *Session) writeFrames(batch []byte) bool {
	s.conn.SetWriteDeadline(time.Now().Add(s.writeTimeout))
	if _, err := s.conn.Write(batch); err != nil {
		if !s.closed.Load() {
			s.log.Debug("寫入錯誤", zap.Error(err))
		}
		return false
	}
	// 僅保留不超過 maxBatchBytes 的緩衝區供後續批次重用，避免偶發超大封包長期佔用連線記憶體。
	if cap(batch) <= maxBatchBytes {
		s.writeBuf = batch[:0]
	}
	return true
}

// appendFrame 寫入 2-byte 訊框長度並使用 EncryptTo 將 data 單趟加密進 batch。
// 原始 data 完全不被修改，確保多連線共用的廣播封包（如移動、特效、聊天）絕對安全。
func (s *Session) appendFrame(batch, data []byte) []byte {
	if len(data) > 0 {
		if entry := s.log.Check(zap.DebugLevel, "TX"); entry != nil {
			entry.Write(
				zap.String("op", fmt.Sprintf("0x%02X(%d)", data[0], data[0])),
				zap.Int("len", len(data)),
			)
		}
	}

	cur := len(batch)
	need := cur + 2 + len(data)
	if need > cap(batch) {
		// 小容量以倍增（至少 1KB）擴充；超過上限一半時直接對齊至 maxBatchBytes，避免自動擴容突破重用門檻。
		newCap := max(cap(batch)*2, minWriteBufBytes)
		if need > maxBatchBytes/2 || newCap > maxBatchBytes {
			newCap = max(need, maxBatchBytes)
		} else if need > newCap {
			newCap = need
		}
		buf := make([]byte, cur, newCap)
		copy(buf, batch)
		batch = buf
	}

	batch = batch[:need]
	binary.LittleEndian.PutUint16(batch[cur:cur+2], uint16(len(data)+2))
	s.cipher.EncryptTo(batch[cur+2:need], data)
	return batch
}
