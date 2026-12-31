package handler_test

// 封包處理層的流程測試工具：處理層接上真實的 system 實作。
// 需要資料庫時設定 L1JGO_TEST_DSN；使用獨立 schema，不碰既有資料。

import (
	"context"
	stdnet "net"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/data/datatest"
	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

const flowSchema = "handler_flow_test"

func newFlowDB(t *testing.T) *persist.DB {
	t.Helper()
	db := connectFlowDB(t)
	exec := func(sql string) {
		if _, err := db.Pool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DROP SCHEMA IF EXISTS ` + flowSchema + ` CASCADE`)
	exec(`CREATE SCHEMA ` + flowSchema)
	t.Cleanup(func() {
		exec(`DROP SCHEMA IF EXISTS ` + flowSchema + ` CASCADE`)
	})
	if err := persist.RunMigrations(t.Context(), db.Pool); err != nil {
		t.Fatal(err)
	}
	return db
}

// connectFlowDB 連到 newFlowDB 建立的 schema，不重建資料；fixture 已建好資料庫、測試還要直接操作時使用。
func connectFlowDB(t *testing.T) *persist.DB {
	t.Helper()
	dsn := os.Getenv("L1JGO_TEST_DSN")
	if dsn == "" {
		t.Skip("未設定 L1JGO_TEST_DSN")
	}
	switch {
	case !strings.Contains(dsn, "://"):
		dsn += " search_path=" + flowSchema
	case strings.Contains(dsn, "?"):
		dsn += "&search_path=" + flowSchema
	default:
		dsn += "?search_path=" + flowSchema
	}
	db, err := persist.NewDB(t.Context(), config.DatabaseConfig{DSN: dsn, MaxOpenConns: 4}, zap.NewNop())
	if err != nil {
		t.Fatal("連線失敗") // 不印出 err，避免帶出 DSN
	}
	t.Cleanup(db.Close)
	return db
}

var flowItems = sync.OnceValues(func() (*data.ItemTable, error) {
	return datatest.Items()
})

func newFlowDeps(t *testing.T) *handler.Deps {
	t.Helper()
	items, err := flowItems()
	if err != nil {
		t.Fatal(err)
	}
	return &handler.Deps{
		World:  world.NewState(),
		Items:  items,
		Log:    zap.NewNop(),
		Config: &config.Config{},
	}
}

func newSession(t *testing.T, id uint64) *l1net.Session {
	t.Helper()
	client, server := stdnet.Pipe()
	t.Cleanup(func() { _ = client.Close() })
	sess := l1net.NewSession(server, id, 8, 256, 0, zap.NewNop())
	t.Cleanup(sess.Close)
	return sess
}

// newPlayer 建立線上玩家；帳號名稱與角色名稱相同。
func newPlayer(t *testing.T, deps *handler.Deps, id int32, name string) (*world.PlayerInfo, *l1net.Session) {
	t.Helper()
	sess := newSession(t, uint64(id))
	sess.AccountName = name
	p := &world.PlayerInfo{
		SessionID: uint64(id), Session: sess, CharID: id, Name: name, Cha: 10,
		X: 33000 + id, Y: 33000, MapID: 4, Known: world.NewKnownEntities(), Inv: world.NewInventory(),
	}
	deps.World.AddPlayer(p)
	return p, sess
}

// drain 取出並回傳目前已送出的封包。
func drain(sess *l1net.Session) (packets [][]byte) {
	sess.FlushOutput()
	for p := sess.OutQueue.Pop(); p != nil; p = sess.OutQueue.Pop() {
		packets = append(packets, p)
	}
	return packets
}

// request 組出客戶端封包內容；參數型別決定寫入寬度。
func request(values ...any) *packet.Reader {
	w := packet.NewWriterWithOpcode(0)
	for _, v := range values {
		switch v := v.(type) {
		case byte:
			w.WriteC(v)
		case uint16:
			w.WriteH(v)
		case int32:
			w.WriteD(v)
		case string:
			w.WriteS(v)
		}
	}
	return packet.NewReader(w.RawBytes())
}

func total(p *world.PlayerInfo, itemID int32) (n int32) {
	for _, it := range p.Inv.Items {
		if it.ItemID == itemID {
			n += it.Count
		}
	}
	return n
}

// give 依正式道具表放入背包。
func give(t *testing.T, deps *handler.Deps, p *world.PlayerInfo, itemID, count int32) *world.InvItem {
	t.Helper()
	info := deps.Items.Get(itemID)
	if info == nil {
		t.Fatalf("道具表沒有 %d", itemID)
	}
	stackable := info.Stackable || itemID == world.AdenaItemID
	return p.Inv.AddItem(itemID, count, info.Name, info.InvGfx, info.Weight, stackable, 1)
}
