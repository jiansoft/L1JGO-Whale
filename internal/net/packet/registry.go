package packet

import (
	"encoding/hex"
	"errors"
	"fmt"

	"go.uber.org/zap"
)

var errEmptyPacket = errors.New("empty packet")

// SessionState 代表客戶端連線目前所處的協定階段。
// Registry 會依據連線當前狀態檢查是否允許執行對應的封包 opcode。
type SessionState int

const (
	StateHandshake         SessionState = iota // 剛建立連線，等待客戶端版本驗證
	StateVersionOK                             // 版本驗證通過，等待帳號登入
	StateAuthenticated                         // 已登入帳號，位於角色選單畫面
	StateInWorld                               // 已進入遊戲世界
	StateReturningToSelect                     // 從遊戲世界返回角色選單過渡中
	StateDisconnecting                         // 斷線清理中
)

// String 回傳連線狀態的可讀名稱（供日誌與錯誤訊息使用）。
func (s SessionState) String() string {
	switch s {
	case StateHandshake:
		return "Handshake"
	case StateVersionOK:
		return "VersionOK"
	case StateAuthenticated:
		return "Authenticated"
	case StateInWorld:
		return "InWorld"
	case StateReturningToSelect:
		return "ReturningToSelect"
	case StateDisconnecting:
		return "Disconnecting"
	default:
		return fmt.Sprintf("Unknown(%d)", int(s))
	}
}

// HandlerFunc 為客戶端封包處理器的回呼簽章。
// 注意：傳入的 Reader 僅在本次回呼期間有效（返回後即歸還物件池）；若需留存位元組請呼叫 Reader.ReadBytes。
// sess 以 any 傳遞以避免 internal/net 與 internal/net/packet 產生循環依賴。
type HandlerFunc func(sess any, r *Reader)

type handlerEntry struct {
	fn        HandlerFunc
	stateMask uint16 // 允許執行的 SessionState 位元遮罩（第 s bit = 1 代表允許狀態 s）
}

// Registry 管理所有客戶端封包 opcode 的處理器路由與狀態權限檢查。
// 由於 opcode 為單一位元組（0..255），採用固定大小陣列與位元遮罩達成 O(1) 零雜湊開銷分派。
type Registry struct {
	handlers   [256]handlerEntry
	registered [256]bool
	log        *zap.Logger
}

// NewRegistry 建立空的封包路由註冊表。
func NewRegistry(log *zap.Logger) *Registry {
	return &Registry{log: log}
}

// Register 註冊指定 opcode 的處理函式，並限制僅在 states 所列的連線狀態下才允許執行。
func (reg *Registry) Register(opcode byte, states []SessionState, fn HandlerFunc) {
	var mask uint16
	for _, s := range states {
		if s >= 0 && s < 16 {
			mask |= 1 << uint(s)
		}
	}
	reg.handlers[opcode] = handlerEntry{fn: fn, stateMask: mask}
	reg.registered[opcode] = true
}

// packetHex 回傳封包開頭的 hex 供除錯。帶有帳號或倉庫密碼的封包不列出內容，避免密碼進到日誌。
func packetHex(data []byte) string {
	switch data[0] {
	case C_OPCODE_LOGIN, C_OPCODE_SHIFT_SERVER, C_OPCODE_WAREHOUSE_CONTROL:
		return "（含密碼，不顯示）"
	}
	return hex.EncodeToString(data[:min(len(data), 32)])
}

// Dispatch 依 data[0] 的 opcode 查找處理器、驗證連線狀態並執行處理函式。
//   - 未註冊的未知 opcode 會安靜忽略（回傳 nil），與原版伺服器相容。
//   - 空封包、不允許的連線狀態或處理器發生 panic 時會回傳錯誤。
func (reg *Registry) Dispatch(sess any, state SessionState, data []byte) error {
	if len(data) == 0 {
		return errEmptyPacket
	}
	opcode := data[0]

	// 僅在 Debug 等級實際啟用時才進行 hex 編碼與字串格式化，避免正式環境每包產生無謂配置。
	if ce := reg.log.Check(zap.DebugLevel, "收到封包"); ce != nil {
		ce.Write(
			zap.Uint8("opcode", opcode),
			zap.Int("size", len(data)),
			zap.String("state", state.String()),
			zap.String("hex", packetHex(data)),
		)
	}

	if !reg.registered[opcode] {
		if ce := reg.log.Check(zap.DebugLevel, "未知操作碼"); ce != nil {
			ce.Write(zap.Uint8("opcode", opcode), zap.String("state", state.String()))
		}
		return nil
	}

	entry := reg.handlers[opcode]
	if state < 0 || state >= 16 || (entry.stateMask&(1<<uint(state))) == 0 {
		reg.log.Warn("操作碼在此狀態下不允許",
			zap.Uint8("opcode", opcode),
			zap.String("state", state.String()),
		)
		return fmt.Errorf("opcode %d not allowed in state %s", opcode, state)
	}

	return reg.safeCall(entry.fn, sess, data, opcode)
}

// safeCall 從物件池借出 Reader 執行 handler，並透過 recover 攔截單一封包處理器的 panic，
// 確保異常封包不會導致整個遊戲伺服器主迴圈崩潰，且 Reader 一律安全歸還。
func (reg *Registry) safeCall(fn HandlerFunc, sess any, data []byte, opcode byte) (err error) {
	r := acquireReader(data)
	defer func() {
		releaseReader(r)
		if rec := recover(); rec != nil {
			reg.log.Error("處理器 panic 已恢復",
				zap.Uint8("opcode", opcode),
				zap.Any("panic", rec),
			)
			err = fmt.Errorf("handler panic for opcode %d: %v", opcode, rec)
		}
	}()
	fn(sess, r)
	return nil
}
