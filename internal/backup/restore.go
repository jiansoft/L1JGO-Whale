package backup

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/l1jgo/server/internal/persist"
)

// ErrInUse 代表還有程式連著資料庫，不能還原。
var ErrInUse = errors.New("還有程式連著資料庫，請先關閉遊戲伺服器、管理網頁與資料庫工具")

// Restore 把備份還原成 dsn 指定的資料庫，回傳原本資料庫改成的名稱（原本不存在時為空字串）。
//
// 資料先還原到一個新的資料庫，全部成功後才互換名稱；原本的資料庫只會改名、不會刪除，
// 中途失敗時也維持原狀。
func Restore(ctx context.Context, dsn, path string, now time.Time) (previous string, err error) {
	m, err := verify(path)
	latest, latestErr := persist.LatestMigration()
	if err := errors.Join(err, latestErr); err != nil {
		return "", err
	}
	if m.Migration > latest {
		return "", fmt.Errorf("備份來自較新的伺服器（資料庫版本 %d，這個伺服器只到 %d），請先更新伺服器", m.Migration, latest)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return "", errors.New("資料庫連線設定格式錯誤") // 不帶出原始錯誤，避免印出密碼
	}
	name := cfg.ConnConfig.Database

	// 建立與改名資料庫不能在該資料庫的連線上做
	adminCfg := cfg.ConnConfig.Copy()
	adminCfg.Database = "postgres"
	admin, err := pgx.ConnectConfig(ctx, adminCfg)
	if err != nil {
		return "", fmt.Errorf("連線資料庫: %w", err)
	}
	defer admin.Close(context.WithoutCancel(ctx))

	exists, err := checkIdle(ctx, admin, name)
	if err != nil {
		return "", err
	}

	stamp := now.Format("20060102_150405")
	fresh := name + "_restore_" + stamp
	if err := createLike(ctx, admin, fresh, name, exists); err != nil {
		return "", fmt.Errorf("建立還原用的資料庫（資料庫帳號需要 CREATEDB 權限）: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, exec(context.WithoutCancel(ctx), admin, `DROP DATABASE IF EXISTS `+quote(fresh)))
		}
	}()

	freshCfg := cfg.Copy()
	freshCfg.ConnConfig.Database = fresh
	if err := fill(ctx, freshCfg, path, m); err != nil {
		return "", err
	}

	if !exists {
		return "", rename(ctx, admin, fresh, name)
	}
	previous = name + "_before_" + stamp
	if err := swap(ctx, admin, name, fresh, previous); err != nil {
		return "", err
	}
	return previous, nil
}

// swap 讓 fresh 取代 name，原本的改名成 previous；換到一半失敗時把原本的名稱改回來。
func swap(ctx context.Context, admin *pgx.Conn, name, fresh, previous string) error {
	if err := rename(ctx, admin, name, previous); err != nil {
		return err
	}
	if err := rename(ctx, admin, fresh, name); err != nil {
		return errors.Join(err, rename(context.WithoutCancel(ctx), admin, previous, name))
	}
	return nil
}

func quote(name string) string { return pgx.Identifier{name}.Sanitize() }

func exec(ctx context.Context, conn *pgx.Conn, sql string) error {
	_, err := conn.Exec(ctx, sql)
	return err
}

// rename 改資料庫名稱；還有連線時 PostgreSQL 會拒絕，這時回傳 ErrInUse。
func rename(ctx context.Context, conn *pgx.Conn, from, to string) error {
	err := exec(ctx, conn, `ALTER DATABASE `+quote(from)+` RENAME TO `+quote(to))
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "55006" {
		return ErrInUse
	}
	return err
}

// checkIdle 回報資料庫是否存在；還有其他連線時回傳 ErrInUse。
func checkIdle(ctx context.Context, admin *pgx.Conn, name string) (exists bool, err error) {
	var users int
	err = admin.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_database WHERE datname = $1),
		(SELECT count(*) FROM pg_stat_activity WHERE datname = $1 AND backend_type = 'client backend')`, name).Scan(&exists, &users)
	if err == nil && users > 0 {
		err = ErrInUse
	}
	return exists, err
}

// createLike 建立新的資料庫；原本的資料庫還在時沿用它的編碼與排序規則。
func createLike(ctx context.Context, admin *pgx.Conn, fresh, name string, exists bool) error {
	sql := `CREATE DATABASE ` + quote(fresh) + ` TEMPLATE template0 ENCODING 'UTF8'`
	if exists {
		var collate, ctype string
		if err := admin.QueryRow(ctx, `SELECT quote_literal(datcollate), quote_literal(datctype) FROM pg_database WHERE datname = $1`,
			name).Scan(&collate, &ctype); err != nil {
			return err
		}
		sql += ` LC_COLLATE ` + collate + ` LC_CTYPE ` + ctype
	}
	return exec(ctx, admin, sql)
}

// fill 建立備份當時版本的表、灌入資料，再升級到目前版本。
func fill(ctx context.Context, cfg *pgxpool.Config, path string, m manifest) error {
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	err = persist.MigrateTo(ctx, pool, m.Migration)
	if err == nil {
		err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return load(ctx, tx, path, m) })
	}
	if err == nil {
		err = persist.RunMigrations(ctx, pool)
	}
	return err
}

func load(ctx context.Context, tx pgx.Tx, path string, m manifest) error {
	r, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("開啟備份檔: %w", err)
	}
	defer r.Close()

	order, err := loadOrder(ctx, tx, m.Tables)
	if err != nil {
		return err
	}
	// migration 會放入預設資料（城堡、血盟小屋等），先清空才不會和備份的內容重複
	for _, t := range order {
		if _, err := tx.Exec(ctx, `TRUNCATE `+quote(t.Name)+` CASCADE`); err != nil {
			return fmt.Errorf("清空 %s: %w", t.Name, err)
		}
	}
	for _, t := range order {
		in, err := r.Open(t.file())
		if err != nil {
			return err
		}
		tag, err := tx.Conn().PgConn().CopyFrom(ctx, in, "COPY "+t.target()+" FROM STDIN")
		_ = in.Close()
		if err != nil {
			return fmt.Errorf("還原 %s: %w", t.Name, err)
		}
		if tag.RowsAffected() != t.Rows {
			return fmt.Errorf("還原 %s：應有 %d 筆，實際 %d 筆", t.Name, t.Rows, tag.RowsAffected())
		}
	}
	for _, s := range m.Sequences {
		if _, err := tx.Exec(ctx, `SELECT setval($1::text::regclass, $2, $3)`, quote(s.Name), s.Value, s.Called); err != nil {
			return fmt.Errorf("還原序號 %s: %w", s.Name, err)
		}
	}
	return nil
}

// loadOrder 依外鍵排序，被參照的表先還原。
func loadOrder(ctx context.Context, tx pgx.Tx, tables []table) ([]table, error) {
	type link struct{ Child, Parent string }
	links, err := query[link](ctx, tx, `
		SELECT child.relname, parent.relname FROM pg_constraint k
		JOIN pg_class child ON child.oid = k.conrelid JOIN pg_class parent ON parent.oid = k.confrelid
		WHERE k.contype = 'f' AND k.conrelid <> k.confrelid AND child.relnamespace = current_schema()::regnamespace`)
	if err != nil {
		return nil, err
	}
	var order []table
	for left := slices.Clone(tables); len(left) > 0; {
		ready := func(t table) bool {
			return !slices.ContainsFunc(links, func(l link) bool {
				return l.Child == t.Name && slices.ContainsFunc(left, func(p table) bool { return p.Name == l.Parent })
			})
		}
		i := slices.IndexFunc(left, ready)
		if i < 0 {
			return nil, fmt.Errorf("資料表的外鍵互相參照，無法決定還原順序（剩 %d 張表）", len(left))
		}
		order = append(order, left[i])
		left = slices.Delete(left, i, i+1)
	}
	return order, nil
}
