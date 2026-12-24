package persist

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// ChatLogRow 是一筆聊天紀錄。
type ChatLogRow struct {
	At       time.Time
	Account  string
	CharID   int32
	CharName string
	ClanName string
	Channel  int16  // 頻道編號，見 migrations/044_chat_log.sql
	Target   string // 密語的對象
	MapID    int32
	X, Y     int32
	Text     string
}

var chatLogColumns = []string{
	"created_at", "account_name", "char_id", "char_name", "clan_name", "channel", "target_name", "map_id", "x", "y", "text",
}

// ChatLogRepo 存取聊天紀錄。
type ChatLogRepo struct {
	db *DB
}

func NewChatLogRepo(db *DB) *ChatLogRepo { return &ChatLogRepo{db: db} }

// Insert 整批寫入；全部成功或全部不寫入。
func (r *ChatLogRepo) Insert(ctx context.Context, rows []ChatLogRow) error {
	_, err := r.db.Pool.CopyFrom(ctx, pgx.Identifier{"chat_log"}, chatLogColumns,
		pgx.CopyFromSlice(len(rows), func(i int) ([]any, error) {
			e := &rows[i]
			return []any{e.At, e.Account, e.CharID, e.CharName, e.ClanName, e.Channel, e.Target, e.MapID, e.X, e.Y, e.Text}, nil
		}))
	return err
}

// Purge 刪除 before 之前的紀錄，回傳刪除筆數。
func (r *ChatLogRepo) Purge(ctx context.Context, before time.Time) (int64, error) {
	tag, err := r.db.Pool.Exec(ctx, `DELETE FROM chat_log WHERE created_at < $1`, before)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
