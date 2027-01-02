package persist

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/config"
)

// 連線不能同時到期，而且要多備幾條，主迴圈存檔時才不用等新的連線建好。
func TestPoolKeepsSpareConnections(t *testing.T) {
	tests := []struct {
		name               string
		open, idle, atHand int
	}{
		{"多備幾條", 20, 5, 5 + spareConns},
		{"不超過上限", 6, 5, 6},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := poolConfig(config.DatabaseConfig{DSN: "postgres://u@127.0.0.1/x", MaxOpenConns: tt.open, MaxIdleConns: tt.idle, ConnMaxLifetime: 30 * time.Minute})
			if err != nil {
				t.Fatal(err)
			}
			if int(c.MaxConns) != tt.open || int(c.MinConns) != tt.atHand {
				t.Errorf("最多 %d 條、至少 %d 條，應該是 %d 與 %d", c.MaxConns, c.MinConns, tt.open, tt.atHand)
			}
			if c.MaxConnLifetime != 30*time.Minute || c.MaxConnLifetimeJitter < 10*time.Minute {
				t.Errorf("存活 %v、錯開 %v，會同時到期", c.MaxConnLifetime, c.MaxConnLifetimeJitter)
			}
		})
	}
}
