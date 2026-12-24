package persist

import (
	"context"
	"net/netip"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/l1jgo/server/internal/ipban"
)

// IPBan 是一筆封鎖的 IP；IP 可以是整段。
type IPBan struct {
	IP        netip.Prefix
	Reason    string
	BannedBy  string
	CreatedAt time.Time
}

// IPBanRepo 保存封鎖的 IP。
type IPBanRepo struct {
	db *DB
}

func NewIPBanRepo(db *DB) *IPBanRepo {
	return &IPBanRepo{db: db}
}

// List 列出所有封鎖的 IP，最新的在前面。
func (r *IPBanRepo) List(ctx context.Context) ([]IPBan, error) {
	rows, _ := r.db.Pool.Query(ctx, // 錯誤由 CollectRows 回報
		`SELECT ip, reason, banned_by, created_at FROM ip_bans ORDER BY created_at DESC, ip`)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[IPBan])
}

// IPs 只取 IP，供連線時比對。
func (r *IPBanRepo) IPs(ctx context.Context) (ipban.List, error) {
	rows, _ := r.db.Pool.Query(ctx, `SELECT ip FROM ip_bans`) // 錯誤由 CollectRows 回報
	return pgx.CollectRows(rows, pgx.RowTo[netip.Prefix])
}

// Add 封鎖一個 IP；已經封鎖的更新原因。
func (r *IPBanRepo) Add(ctx context.Context, ip netip.Prefix, reason, by string) error {
	_, err := r.db.Pool.Exec(ctx,
		`INSERT INTO ip_bans (ip, reason, banned_by) VALUES ($1, $2, $3)
		 ON CONFLICT (ip) DO UPDATE SET reason = $2, banned_by = $3, created_at = NOW()`,
		ip, reason, by)
	return err
}

// Remove 解除封鎖；ip 不在名單內時回傳 false。
func (r *IPBanRepo) Remove(ctx context.Context, ip netip.Prefix) (bool, error) {
	tag, err := r.db.Pool.Exec(ctx, `DELETE FROM ip_bans WHERE ip = $1`, ip)
	return tag.RowsAffected() > 0, err
}
