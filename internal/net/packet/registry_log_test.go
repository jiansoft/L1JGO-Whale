package packet

import (
	"encoding/hex"
	"strings"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

// TestDispatchHidesPasswords 帶密碼的封包不能把內容寫進除錯日誌。
func TestDispatchHidesPasswords(t *testing.T) {
	tests := []struct {
		name   string
		opcode byte
		hidden bool
	}{
		{"登入", C_OPCODE_LOGIN, true},
		{"自動登入", C_OPCODE_SHIFT_SERVER, true},
		{"倉庫密碼", C_OPCODE_WAREHOUSE_CONTROL, true},
		{"一般封包", C_OPCODE_MOVE, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			core, logs := observer.New(zapcore.DebugLevel)
			reg := NewRegistry(zap.New(core))
			data := append([]byte{tt.opcode}, "secret-password"...)
			if err := reg.Dispatch(nil, StateHandshake, data); err != nil {
				t.Fatal(err)
			}
			entries := logs.FilterMessage("收到封包").All()
			if len(entries) != 1 {
				t.Fatalf("日誌筆數 %d", len(entries))
			}
			got, _ := entries[0].ContextMap()["hex"].(string)
			if leaked := strings.Contains(got, hex.EncodeToString([]byte("secret"))); leaked == tt.hidden {
				t.Fatalf("hex = %q，應隱藏 = %v", got, tt.hidden)
			}
		})
	}
}
