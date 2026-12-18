package system

// 高風險流程（倉庫、交易、拍賣…）的測試工具。
// 需要資料庫時設定 L1JGO_TEST_DSN；每個測試在獨立 schema 跑正式 migrations，不碰既有資料。

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

const flowTestSchema = "system_flow_test"

func newFlowDB(t *testing.T) *persist.DB {
	t.Helper()
	dsn := os.Getenv("L1JGO_TEST_DSN")
	if dsn == "" {
		t.Skip("未設定 L1JGO_TEST_DSN")
	}
	switch {
	case !strings.Contains(dsn, "://"):
		dsn += " search_path=" + flowTestSchema
	case strings.Contains(dsn, "?"):
		dsn += "&search_path=" + flowTestSchema
	default:
		dsn += "?search_path=" + flowTestSchema
	}
	db, err := persist.NewDB(t.Context(), config.DatabaseConfig{DSN: dsn, MaxOpenConns: 4}, zap.NewNop())
	if err != nil {
		t.Fatal("連線失敗") // 不印出 err，避免帶出 DSN
	}
	exec := func(sql string) {
		if _, err := db.Pool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DROP SCHEMA IF EXISTS ` + flowTestSchema + ` CASCADE`)
	exec(`CREATE SCHEMA ` + flowTestSchema)
	t.Cleanup(func() {
		exec(`DROP SCHEMA IF EXISTS ` + flowTestSchema + ` CASCADE`)
		db.Close()
	})
	if err := persist.RunMigrations(t.Context(), db.Pool); err != nil {
		t.Fatal(err)
	}
	return db
}

var flowItems = sync.OnceValues(func() (*data.ItemTable, error) {
	return data.LoadItemTable("../../data/yaml/weapon_list.yaml", "../../data/yaml/armor_list.yaml", "../../data/yaml/etcitem_list.yaml")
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

// newFlowPlayer 建立線上玩家；帳號名稱與角色名稱相同。
func newFlowPlayer(t *testing.T, deps *handler.Deps, id int32, name string) (*world.PlayerInfo, *l1net.Session) {
	t.Helper()
	sess := newSkillTestSession(t, uint64(id))
	sess.AccountName = name
	p := addSkillTestPlayer(deps.World, &world.PlayerInfo{
		SessionID: uint64(id), Session: sess, CharID: id, Name: name,
		X: 33000 + id, Y: 33000, MapID: 4, Known: world.NewKnownEntities(),
	})
	return p, sess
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

// total 回傳背包中某道具的總數量。
func total(p *world.PlayerInfo, itemID int32) (n int32) {
	for _, it := range p.Inv.Items {
		if it.ItemID == itemID {
			n += it.Count
		}
	}
	return
}

// dwords 組出「opcode 之後是一串 int32」的封包讀取器。
func dwords(values ...int32) *packet.Reader {
	w := packet.NewWriterWithOpcode(0)
	for _, v := range values {
		w.WriteD(v)
	}
	return packet.NewReader(w.RawBytes())
}

// seedFlowChars 在測試 schema 建立指定 ID 的角色資料列，讓需要寫入整份背包
// （character_items 有外鍵）的流程可以成功提交。
func seedFlowChars(t *testing.T, db *persist.DB, ids ...int32) {
	t.Helper()
	ctx := context.Background()
	if _, err := db.Pool.Exec(ctx, `INSERT INTO accounts (name, password_hash) VALUES ('flowseed', '') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if _, err := db.Pool.Exec(ctx, `INSERT INTO characters
			(id, account_name, name, class_type, sex, class_id, str, dex, con, wis, cha, intel, hp, mp, max_hp, max_mp)
			VALUES ($1::int, 'flowseed', 'flowseed' || $1::int::text, 0, 0, 0, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10)
			ON CONFLICT (id) DO NOTHING`, id); err != nil {
			t.Fatal(err)
		}
	}
}
