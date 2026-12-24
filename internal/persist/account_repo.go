package persist

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

type AccountRow struct {
	Name              string
	PasswordHash      string
	AccessLevel       int16
	CharacterSlot     int16
	IP                string
	Host              string
	Banned            bool
	Online            bool
	WarehousePassword int32
	CreatedAt         time.Time
	LastActive        *time.Time
}

type AccountRepo struct {
	db *DB
}

func NewAccountRepo(db *DB) *AccountRepo {
	return &AccountRepo{db: db}
}

func (r *AccountRepo) Load(ctx context.Context, name string) (*AccountRow, error) {
	row := &AccountRow{}
	err := r.db.Pool.QueryRow(ctx,
		`SELECT name, password_hash, access_level, character_slot,
		        COALESCE(ip,''), COALESCE(host,''), banned, online, warehouse_password,
		        created_at, last_active
		 FROM accounts WHERE name = $1`, name,
	).Scan(
		&row.Name, &row.PasswordHash, &row.AccessLevel, &row.CharacterSlot,
		&row.IP, &row.Host, &row.Banned, &row.Online, &row.WarehousePassword,
		&row.CreatedAt, &row.LastActive,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return row, nil
}

func (r *AccountRepo) Create(ctx context.Context, name, rawPassword, ip, host string) (*AccountRow, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(rawPassword), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	row := &AccountRow{
		Name:         name,
		PasswordHash: string(hash),
		IP:           ip,
		Host:         host,
		CreatedAt:    now,
		LastActive:   &now,
	}
	_, err = r.db.Pool.Exec(ctx,
		`INSERT INTO accounts (name, password_hash, ip, host, last_active)
		 VALUES ($1, $2, $3, $4, $5)`,
		row.Name, row.PasswordHash, row.IP, row.Host, row.LastActive,
	)
	if err != nil {
		return nil, err
	}
	return row, nil
}

func (r *AccountRepo) ValidatePassword(hash string, rawPassword string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(rawPassword)) == nil
}

// Names 列出所有帳號。
func (r *AccountRepo) Names(ctx context.Context) ([]string, error) {
	rows, _ := r.db.Pool.Query(ctx, `SELECT name FROM accounts ORDER BY name`) // 錯誤由 CollectRows 回報
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// NamesByCharLevel 列出有等級在 low～high 之間的角色的帳號，不含等待刪除的角色。
func (r *AccountRepo) NamesByCharLevel(ctx context.Context, low, high int16) ([]string, error) {
	rows, _ := r.db.Pool.Query(ctx, `SELECT DISTINCT account_name FROM characters
		WHERE level BETWEEN $1 AND $2 AND deleted_at IS NULL ORDER BY account_name`, low, high) // 錯誤由 CollectRows 回報
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// SetBanned 封鎖或解除封鎖帳號。
func (r *AccountRepo) SetBanned(ctx context.Context, name string, banned bool) error {
	_, err := r.db.Pool.Exec(ctx, `UPDATE accounts SET banned = $2 WHERE name = $1`, name, banned)
	return err
}

// BannedOnline 列出已封鎖但仍在線上的帳號。
func (r *AccountRepo) BannedOnline(ctx context.Context) ([]string, error) {
	rows, _ := r.db.Pool.Query(ctx, `SELECT name FROM accounts WHERE banned AND online`) // 錯誤由 CollectRows 回報
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// MarkOnline 將帳號標記為上線並更新最後活動時間；帳號已在線上或已封鎖時不變並回傳 false。
// 檢查與標記是同一句 SQL，兩條連線同時登入同一帳號時只有一條會成功。
func (r *AccountRepo) MarkOnline(ctx context.Context, name, ip string) (bool, error) {
	tag, err := r.db.Pool.Exec(ctx,
		`UPDATE accounts SET online = TRUE, last_active = NOW(), ip = $2 WHERE name = $1 AND NOT online AND NOT banned`,
		name, ip,
	)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (r *AccountRepo) SetOnline(ctx context.Context, name string, online bool) error {
	_, err := r.db.Pool.Exec(ctx,
		`UPDATE accounts SET online = $2 WHERE name = $1`,
		name, online,
	)
	return err
}

// AddCharacterSlot 替帳號增加一個角色欄位；已經有 limit 個額外欄位時不變並回傳 false。
func (r *AccountRepo) AddCharacterSlot(ctx context.Context, name string, limit int16) (bool, error) {
	tag, err := r.db.Pool.Exec(ctx,
		`UPDATE accounts SET character_slot = character_slot + 1 WHERE name = $1 AND character_slot < $2`,
		name, limit,
	)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// UpdateWarehousePassword 更新帳號的倉庫密碼（Java: AccountReading.updateWarehouse）。
func (r *AccountRepo) UpdateWarehousePassword(ctx context.Context, name string, pass int32) error {
	_, err := r.db.Pool.Exec(ctx,
		`UPDATE accounts SET warehouse_password = $2 WHERE name = $1`,
		name, pass,
	)
	return err
}
