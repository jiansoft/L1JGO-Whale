// Package backup 備份與還原遊戲資料庫，不需要另外安裝 PostgreSQL 的工具。
//
// 備份檔是一個 zip：每張表一個檔案（PostgreSQL COPY 格式），外加 manifest.json 記錄
// 資料庫版本、欄位、筆數與序號。表結構不在備份裡，還原時由伺服器內建的 migration 建立。
package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	formatVersion = 1
	manifestName  = "manifest.json"

	filePrefix = "l1jgo-"
	fileSuffix = ".zip"
	fileTime   = "20060102-150405"
)

type manifest struct {
	Format    int        `json:"format"`
	CreatedAt time.Time  `json:"created_at"`
	Migration int64      `json:"migration"` // 備份當時的資料庫版本
	Tables    []table    `json:"tables"`
	Sequences []sequence `json:"sequences"`
}

type table struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Rows    int64    `json:"rows"`
}

func (t table) file() string { return "tables/" + t.Name + ".copy" }

// columnList 是用逗號隔開的欄位。
func (t table) columnList() string {
	columns := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		columns[i] = pgx.Identifier{c}.Sanitize()
	}
	return strings.Join(columns, ", ")
}

// target 是還原時 COPY 指令裡的「表 (欄位…)」。
func (t table) target() string {
	return pgx.Identifier{t.Name}.Sanitize() + " (" + t.columnList() + ")"
}

// export 是備份用的 COPY 指令。分開存放的表不能直接 COPY，所以一律用查詢。
func (t table) export() string {
	return "COPY (SELECT " + t.columnList() + " FROM " + pgx.Identifier{t.Name}.Sanitize() + ") TO STDOUT"
}

type sequence struct {
	Name   string `json:"name"`
	Value  int64  `json:"value"`
	Called bool   `json:"called"`
}

// Create 在 dir 建立一份備份並回傳路徑。先寫到暫存檔、讀回檢查無誤後才改成正式檔名，
// 所以正式檔名的備份一定是完整的。
func Create(ctx context.Context, pool *pgxpool.Pool, dir string, now time.Time) (path string, err error) {
	// 備份含帳號的密碼雜湊，只讓執行伺服器的使用者讀取。
	dirErr := os.MkdirAll(dir, 0o700)
	f, err := os.CreateTemp(dir, filePrefix+"*.tmp")
	if err != nil {
		return "", fmt.Errorf("建立備份檔: %w", errors.Join(dirErr, err))
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(f.Name()))
		}
	}()
	err = errors.Join(write(ctx, pool, f, now), f.Sync(), f.Close())
	if err == nil {
		_, err = verify(f.Name())
	}
	if err != nil {
		return "", err
	}
	path = filepath.Join(dir, filePrefix+now.Format(fileTime)+fileSuffix)
	return path, os.Rename(f.Name(), path)
}

// write 在同一個唯讀快照裡讀出所有表，備份期間遊戲照常讀寫也不會前後不一致。
func write(ctx context.Context, pool *pgxpool.Pool, w io.Writer, now time.Time) error {
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	return pgx.BeginTxFunc(ctx, pool, opts, func(tx pgx.Tx) error {
		m, err := describe(ctx, tx)
		if err != nil {
			return fmt.Errorf("讀取資料庫結構: %w", err)
		}
		m.Format, m.CreatedAt = formatVersion, now

		zw := zip.NewWriter(w)
		for i := range m.Tables {
			t := &m.Tables[i]
			out, err := zw.Create(t.file())
			if err == nil {
				var tag pgconn.CommandTag
				tag, err = tx.Conn().PgConn().CopyTo(ctx, out, t.export())
				t.Rows = tag.RowsAffected()
			}
			if err != nil {
				return fmt.Errorf("備份 %s: %w", t.Name, err)
			}
		}
		out, err := zw.Create(manifestName)
		if err == nil {
			err = json.NewEncoder(out).Encode(m)
		}
		return errors.Join(err, zw.Close())
	})
}

// describe 列出要備份的表與序號，分開存放的表只列整張、不列每一塊；goose 的版本表由還原時的 migration 自己建立，不備份。
// 道具流向紀錄（item_flow）也不備份：人多時一天上千萬筆，比其他資料加起來大幾十倍，還原後從空的開始記。
func describe(ctx context.Context, tx pgx.Tx) (manifest, error) {
	var m manifest
	if err := tx.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&m.Migration); err != nil {
		return m, err
	}
	var tablesErr, sequencesErr error
	m.Tables, tablesErr = query[table](ctx, tx, `
		SELECT c.relname, array_agg(a.attname::text ORDER BY a.attnum), 0::bigint
		FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid
		WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind IN ('r', 'p') AND NOT c.relispartition AND c.relname NOT IN ('goose_db_version', 'item_flow')
			AND a.attnum > 0 AND NOT a.attisdropped AND a.attgenerated = ''
		GROUP BY c.relname ORDER BY c.relname`)
	m.Sequences, sequencesErr = query[sequence](ctx, tx, `
		SELECT sequencename, COALESCE(last_value, start_value), last_value IS NOT NULL FROM pg_sequences
		WHERE schemaname = current_schema() AND sequencename NOT LIKE 'goose_db_version%' ORDER BY sequencename`)
	return m, errors.Join(tablesErr, sequencesErr)
}

// query 讀出全部結果；查詢本身的錯誤也由 CollectRows 回報。
func query[T any](ctx context.Context, tx pgx.Tx, sql string) ([]T, error) {
	rows, _ := tx.Query(ctx, sql)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[T])
}

// verify 完整讀過備份檔：zip 的檢查碼、每張表的筆數都要相符。
func verify(path string) (manifest, error) {
	r, err := zip.OpenReader(path)
	if err != nil {
		return manifest{}, fmt.Errorf("開啟備份檔: %w", err)
	}
	defer r.Close()
	m, err := readManifest(&r.Reader)
	if err != nil {
		return m, err
	}
	for _, t := range m.Tables {
		in, err := r.Open(t.file())
		if err != nil {
			return m, fmt.Errorf("備份檔缺少 %s: %w", t.Name, err)
		}
		var lines lineCounter
		_, err = io.Copy(&lines, in)
		_ = in.Close()
		if err != nil {
			return m, fmt.Errorf("備份檔損壞（%s）: %w", t.Name, err)
		}
		if int64(lines) != t.Rows {
			return m, fmt.Errorf("備份檔損壞：%s 應有 %d 筆，實際 %d 筆", t.Name, t.Rows, lines)
		}
	}
	return m, nil
}

func readManifest(r *zip.Reader) (manifest, error) {
	var m manifest
	in, err := r.Open(manifestName)
	if err != nil {
		return m, fmt.Errorf("不是 L1JGO 的備份檔: %w", err)
	}
	defer in.Close()
	if err := json.NewDecoder(in).Decode(&m); err != nil {
		return m, fmt.Errorf("備份檔損壞: %w", err)
	}
	if m.Format != formatVersion {
		return m, fmt.Errorf("不支援的備份格式 %d", m.Format)
	}
	return m, nil
}

// lineCounter 計算換行數；COPY 格式一筆資料一行，內容裡的換行會被跳脫。
type lineCounter int64

func (c *lineCounter) Write(p []byte) (int, error) {
	*c += lineCounter(bytes.Count(p, []byte{'\n'}))
	return len(p), nil
}

// list 依時間由舊到新列出 dir 裡的備份時間；目錄不存在時回傳空清單。
func list(dir string) ([]time.Time, error) {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var times []time.Time
	for _, e := range entries {
		name := strings.TrimSuffix(strings.TrimPrefix(e.Name(), filePrefix), fileSuffix)
		at, err := time.ParseInLocation(fileTime, name, time.Local)
		if err == nil && e.Name() == filePrefix+name+fileSuffix && !e.IsDir() {
			times = append(times, at)
		}
	}
	slices.SortFunc(times, time.Time.Compare)
	return times, nil
}

// prune 刪除 before 之前的備份，但一定留下最新的一份。只碰檔名符合備份格式的檔案。
func prune(dir string, before time.Time) error {
	times, err := list(dir)
	if err != nil || len(times) == 0 {
		return err
	}
	var errs []error
	for _, at := range times[:len(times)-1] {
		if at.Before(before) {
			errs = append(errs, os.Remove(filepath.Join(dir, filePrefix+at.Format(fileTime)+fileSuffix)))
		}
	}
	return errors.Join(errs...)
}
