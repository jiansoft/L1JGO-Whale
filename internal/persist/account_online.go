package persist

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// ErrOnlineStateOwned 表示同一個資料庫（schema）已有另一個遊戲伺服器在執行。
var ErrOnlineStateOwned = errors.New("another game server owns this database's account online state")

// OnlineLease 是伺服器執行期間持有的在線狀態租約（專用連線上的 advisory lock）。
// 持有期間在線狀態只由這個伺服器管理；連線關閉時鎖自動釋放。
type OnlineLease struct {
	conn *pgx.Conn
}

// Close 把所有帳號與角色標成離線並釋放租約，要在替玩家存檔之後呼叫。nil 或重複呼叫皆安全。
// 清除失敗時仍會釋放租約，留給下次啟動時清除。
func (l *OnlineLease) Close(ctx context.Context) error {
	if l == nil || l.conn == nil {
		return nil
	}
	_, err := clearOnline(ctx, l.conn)
	err = errors.Join(err, l.conn.Close(ctx))
	l.conn = nil
	return err
}

// clearOnline 把所有帳號與角色標成離線，回傳原本在線的帳號數。
func clearOnline(ctx context.Context, conn *pgx.Conn) (accounts int64, err error) {
	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE accounts SET online = false WHERE online`)
		if err != nil {
			return fmt.Errorf("reset account online state: %w", err)
		}
		accounts = tag.RowsAffected()
		if _, err := tx.Exec(ctx, `UPDATE characters SET online_status = false WHERE online_status`); err != nil {
			return fmt.Errorf("reset character online state: %w", err)
		}
		return nil
	})
	return accounts, err
}

// BeginOnlineState 在接受連線前取得在線狀態租約，並清除上次當機殘留的
// accounts.online 與 characters.online_status。
// Java: GameServer 啟動時呼叫 Account.InitialOnlineStatus / CharacterTable.clearOnlineStatus。
//
// 鎖以 current_schema 區分，第二個使用同一 schema 的伺服器會拿到 ErrOnlineStateOwned，
// 不會把第一個伺服器上線中的帳號誤清成離線。
func (r *AccountRepo) BeginOnlineState(ctx context.Context) (*OnlineLease, int64, error) {
	conn, err := pgx.ConnectConfig(ctx, r.db.Pool.Config().ConnConfig.Copy())
	if err != nil {
		return nil, 0, fmt.Errorf("connect online lease: %w", err)
	}
	ok := false
	defer func() {
		if !ok { // 沒拿到租約時不可清除在線狀態，那屬於另一個伺服器
			_ = conn.Close(context.Background())
		}
	}()

	var locked bool
	if err := conn.QueryRow(ctx,
		`SELECT pg_try_advisory_lock(hashtextextended(current_schema() || ':l1jgo:account-online', 0))`,
	).Scan(&locked); err != nil {
		return nil, 0, fmt.Errorf("lock account online state: %w", err)
	}
	if !locked {
		return nil, 0, ErrOnlineStateOwned
	}

	stale, err := clearOnline(ctx, conn)
	if err != nil {
		return nil, 0, err
	}
	ok = true
	return &OnlineLease{conn: conn}, stale, nil
}
