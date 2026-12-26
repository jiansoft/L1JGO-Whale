package persist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

type CharacterRow struct {
	ID           int32
	AccountName  string
	Name         string
	ClassType    int16
	Sex          int16
	ClassID      int32
	Str          int16
	Dex          int16
	Con          int16
	Wis          int16
	Cha          int16
	Intel        int16
	Level        int16
	Exp          int64
	HP           int32
	MP           int32
	MaxHP        int32
	MaxMP        int32
	AC           int16
	X            int32
	Y            int32
	MapID        int16
	Heading      int16
	Lawful       int32
	Title        string
	ClanID       int32
	ClanName     string
	ClanRank     int16
	PKCount      int32
	LastPK       *time.Time // 上次殺害無辜玩家的時間，nil 是沒有
	LastElfPK    *time.Time // 上次殺害同族妖精的時間，nil 是沒有
	HellTime     int32      // 剩餘的地獄刑期（秒）
	HomeTownID   int32      // 居住的村莊，-1 = 本月退出
	Contribution int32      // 本月的村莊貢獻度
	TownPay      int32      // 還沒領的村莊福利金
	Karma        int32
	BonusStats   int16
	ElixirStats  int16
	PartnerID    int32
	Food         int16
	HighLevel    int16
	ExpRes       int16 // 1 = 死亡扣過經驗，可找回一次
	ElfAttr      int16 // 妖精屬性：0=無、1=地、2=火、4=水、8=風
	AccessLevel  int16
	Birthday     int32
	DeletedAt    *time.Time
	InitialStats []int16 // 創角時分配的能力，見 charcalc.InitialStats；空的是沒有紀錄
}

type CharacterRepo struct {
	db *DB
}

func NewCharacterRepo(db *DB) *CharacterRepo {
	return &CharacterRepo{db: db}
}

// LoadByAccount 載入帳號的所有角色，包含等待刪除的（DeletedAt 有值）。
func (r *CharacterRepo) LoadByAccount(ctx context.Context, accountName string) ([]CharacterRow, error) {
	rows, err := r.db.Pool.Query(ctx,
		`SELECT id, account_name, name, class_type, sex, class_id,
		        str, dex, con, wis, cha, intel,
		        level, exp, hp, mp, max_hp, max_mp, ac,
		        x, y, map_id, heading,
		        lawful, title, clan_id, clan_name, clan_rank,
		        pk_count, karma, bonus_stats, elixir_stats, partner_id,
		        food, high_level, access_level, birthday, deleted_at, exp_res, elf_attr,
		        hell_time, home_town_id, contribution, town_pay, initial_stats, last_pk, last_elf_pk
		 FROM characters
		 WHERE account_name = $1
		 ORDER BY id`, accountName,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []CharacterRow
	for rows.Next() {
		var c CharacterRow
		if err := rows.Scan(
			&c.ID, &c.AccountName, &c.Name, &c.ClassType, &c.Sex, &c.ClassID,
			&c.Str, &c.Dex, &c.Con, &c.Wis, &c.Cha, &c.Intel,
			&c.Level, &c.Exp, &c.HP, &c.MP, &c.MaxHP, &c.MaxMP, &c.AC,
			&c.X, &c.Y, &c.MapID, &c.Heading,
			&c.Lawful, &c.Title, &c.ClanID, &c.ClanName, &c.ClanRank,
			&c.PKCount, &c.Karma, &c.BonusStats, &c.ElixirStats, &c.PartnerID,
			&c.Food, &c.HighLevel, &c.AccessLevel, &c.Birthday, &c.DeletedAt, &c.ExpRes, &c.ElfAttr,
			&c.HellTime, &c.HomeTownID, &c.Contribution, &c.TownPay, &c.InitialStats, &c.LastPK, &c.LastElfPK,
		); err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	return result, rows.Err()
}

func (r *CharacterRepo) Create(ctx context.Context, c *CharacterRow) error {
	return r.db.Pool.QueryRow(ctx,
		`INSERT INTO characters (
			account_name, name, class_type, sex, class_id,
			str, dex, con, wis, cha, intel,
			level, exp, hp, mp, max_hp, max_mp, ac,
			x, y, map_id, heading,
			lawful, title, clan_id, clan_name, clan_rank,
			pk_count, karma, bonus_stats, elixir_stats, partner_id,
			food, high_level, access_level, birthday, initial_stats
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,
			$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,
			$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,$34,$35,$36,COALESCE($37::smallint[],'{}')
		) RETURNING id`,
		c.AccountName, c.Name, c.ClassType, c.Sex, c.ClassID,
		c.Str, c.Dex, c.Con, c.Wis, c.Cha, c.Intel,
		c.Level, c.Exp, c.HP, c.MP, c.MaxHP, c.MaxMP, c.AC,
		c.X, c.Y, c.MapID, c.Heading,
		c.Lawful, c.Title, c.ClanID, c.ClanName, c.ClanRank,
		c.PKCount, c.Karma, c.BonusStats, c.ElixirStats, c.PartnerID,
		c.Food, c.HighLevel, c.AccessLevel, c.Birthday, c.InitialStats,
	).Scan(&c.ID)
}

func (r *CharacterRepo) NameExists(ctx context.Context, name string) (bool, error) {
	var exists bool
	err := r.db.Pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM characters WHERE name = $1)`, name,
	).Scan(&exists)
	return exists, err
}

// CountByAccount 回傳帳號有幾個角色；等待刪除的還佔著欄位，也要算。
func (r *CharacterRepo) CountByAccount(ctx context.Context, accountName string) (int, error) {
	var count int
	err := r.db.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM characters WHERE account_name = $1`,
		accountName,
	).Scan(&count)
	return count, err
}

// ScheduleDeletion 讓角色在 7 天後刪除；pending 為 false 時取消，角色可以繼續使用。
func (r *CharacterRepo) ScheduleDeletion(ctx context.Context, id int32, pending bool) error {
	_, err := r.db.Pool.Exec(ctx,
		`UPDATE characters SET deleted_at = CASE WHEN $2 THEN NOW() + INTERVAL '7 days' END WHERE id = $1`,
		id, pending,
	)
	return err
}

// Delete 刪除角色，連同血盟的成員名單，回傳真的刪掉的角色。
// 盟主要先處理血盟才能刪，會跳過，不影響其他人。
func (r *CharacterRepo) Delete(ctx context.Context, ids ...int32) ([]int32, error) {
	rows, _ := r.db.Pool.Query(ctx, // 錯誤由 CollectRows 回報
		`WITH gone AS (
			SELECT id FROM characters c
			WHERE id = ANY($1) AND NOT EXISTS (SELECT 1 FROM clans WHERE leader_id = c.id)
		), members AS (
			DELETE FROM clan_members WHERE char_id IN (SELECT id FROM gone)
		)
		DELETE FROM characters WHERE id IN (SELECT id FROM gone) RETURNING id`, ids)
	return pgx.CollectRows(rows, pgx.RowTo[int32])
}

// CleanExpiredDeletions 刪除這個帳號等待期滿的角色，回傳刪掉的角色。
func (r *CharacterRepo) CleanExpiredDeletions(ctx context.Context, accountName string) ([]int32, error) {
	rows, _ := r.db.Pool.Query(ctx, // 錯誤由 CollectRows 回報
		`SELECT id FROM characters WHERE account_name = $1 AND deleted_at <= NOW()`, accountName)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int32])
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return r.Delete(ctx, ids...)
}

// SavePosition updates the character's position in the database.
func (r *CharacterRepo) SavePosition(ctx context.Context, name string, x, y int32, mapID, heading int16) error {
	_, err := r.db.Pool.Exec(ctx,
		`UPDATE characters SET x = $1, y = $2, map_id = $3, heading = $4 WHERE name = $5`,
		x, y, mapID, heading, name,
	)
	return err
}

// SetOnline 記錄角色是不是在遊戲裡（l1j-tw CharacterTable.updateOnlineStatus）；當機殘留的由 BeginOnlineState 清除。
func (r *CharacterRepo) SetOnline(ctx context.Context, id int32, online bool) error {
	_, err := r.db.Pool.Exec(ctx, setOnlineSQL, id, online)
	return err
}

const setOnlineSQL = `UPDATE characters SET online_status = $2 WHERE id = $1`

// SaveCharacter updates all mutable character fields (position, stats, combat, clan).
func (r *CharacterRepo) SaveCharacter(ctx context.Context, c *CharacterRow) error {
	_, err := r.db.Pool.Exec(ctx, `UPDATE characters SET `+characterColumns+` WHERE name = $38`, characterValues(c)...)
	return err
}

// characterColumns 是存檔時寫入的欄位，$1～$37 依序是 characterValues 的內容，$38 是名稱。
const characterColumns = `
			level = $1, exp = $2, hp = $3, mp = $4, max_hp = $5, max_mp = $6,
			x = $7, y = $8, map_id = $9, heading = $10,
			lawful = $11, str = $12, dex = $13, con = $14, wis = $15, cha = $16, intel = $17,
			bonus_stats = $18, elixir_stats = $19,
			clan_id = $20, clan_name = $21, clan_rank = $22,
			title = $23, karma = $24, pk_count = $25, food = $26,
			high_level = $27, exp_res = $28, partner_id = $29, elf_attr = $30,
			hell_time = $31, home_town_id = $32, contribution = $33, town_pay = $34,
			initial_stats = COALESCE($35::smallint[],'{}'), last_pk = $36, last_elf_pk = $37`

func characterValues(c *CharacterRow) []any {
	return []any{
		c.Level, c.Exp, c.HP, c.MP, c.MaxHP, c.MaxMP,
		c.X, c.Y, c.MapID, c.Heading,
		c.Lawful, c.Str, c.Dex, c.Con, c.Wis, c.Cha, c.Intel,
		c.BonusStats, c.ElixirStats,
		c.ClanID, c.ClanName, c.ClanRank,
		c.Title, c.Karma, c.PKCount, c.Food,
		c.HighLevel, c.ExpRes, c.PartnerID, c.ElfAttr,
		c.HellTime, c.HomeTownID, c.Contribution, c.TownPay, c.InitialStats, c.LastPK, c.LastElfPK,
		c.Name,
	}
}

// BookmarkRow represents a single bookmark in the JSONB bookmarks column.
type BookmarkRow struct {
	ID    int32  `json:"id"`
	Name  string `json:"name"`
	X     int32  `json:"x"`
	Y     int32  `json:"y"`
	MapID int16  `json:"map_id"`
}

// LoadBookmarks loads the bookmarks JSONB column for a character.
func (r *CharacterRepo) LoadBookmarks(ctx context.Context, name string) ([]BookmarkRow, error) {
	var raw []byte
	err := r.db.Pool.QueryRow(ctx,
		`SELECT COALESCE(bookmarks, '[]'::jsonb) FROM characters WHERE name = $1 AND deleted_at IS NULL`, name,
	).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var bookmarks []BookmarkRow
	if err := json.Unmarshal(raw, &bookmarks); err != nil {
		return nil, err
	}
	return bookmarks, nil
}

// SaveBookmarks saves the bookmarks JSONB column for a character.
func (r *CharacterRepo) SaveBookmarks(ctx context.Context, name string, bookmarks []BookmarkRow) error {
	return r.saveJSON(ctx, saveBookmarksSQL, name, bookmarks)
}

const (
	saveBookmarksSQL = `UPDATE characters SET bookmarks = $1 WHERE name = $2`
	saveSpellsSQL    = `UPDATE characters SET known_spells = $1 WHERE name = $2`
	saveMapTimesSQL  = `UPDATE characters SET map_times = $1 WHERE name = $2`
)

// saveJSON 把 value 轉成 JSON 寫進角色的一個 JSONB 欄位。
func (r *CharacterRepo) saveJSON(ctx context.Context, sql, name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = r.db.Pool.Exec(ctx, sql, data, name)
	return err
}

// LoadKnownSpells loads the known_spells JSONB column for a character.
func (r *CharacterRepo) LoadKnownSpells(ctx context.Context, name string) ([]int32, error) {
	var raw []byte
	err := r.db.Pool.QueryRow(ctx,
		`SELECT COALESCE(known_spells, '[]'::jsonb) FROM characters WHERE name = $1 AND deleted_at IS NULL`, name,
	).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var spells []int32
	if err := json.Unmarshal(raw, &spells); err != nil {
		return nil, err
	}
	return spells, nil
}

// SaveKnownSpells saves the known_spells JSONB column for a character.
func (r *CharacterRepo) SaveKnownSpells(ctx context.Context, name string, spells []int32) error {
	return r.saveJSON(ctx, saveSpellsSQL, name, spellsOrEmpty(spells))
}

// spellsOrEmpty 沒有學過魔法時寫空陣列（不可是 null）。
func spellsOrEmpty(spells []int32) []int32 {
	if spells == nil {
		return []int32{}
	}
	return spells
}

// LoadCharConfig loads the raw character config blob (hotkeys, UI positions).
func (r *CharacterRepo) LoadCharConfig(ctx context.Context, charID int32) ([]byte, error) {
	var data []byte
	err := r.db.Pool.QueryRow(ctx,
		`SELECT char_config FROM characters WHERE id = $1 AND deleted_at IS NULL`, charID,
	).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return data, nil
}

// SaveCharConfig saves the raw character config blob (hotkeys, UI positions).
func (r *CharacterRepo) SaveCharConfig(ctx context.Context, charID int32, data []byte) error {
	_, err := r.db.Pool.Exec(ctx,
		`UPDATE characters SET char_config = $1 WHERE id = $2`,
		data, charID,
	)
	return err
}

// LoadMapTimes 載入角色的限時地圖已使用時間（JSONB）。
// key = 組別 OrderID, value = 已使用秒數。
func (r *CharacterRepo) LoadMapTimes(ctx context.Context, name string) (map[int]int, error) {
	var raw []byte
	err := r.db.Pool.QueryRow(ctx,
		`SELECT COALESCE(map_times, '{}'::jsonb) FROM characters WHERE name = $1 AND deleted_at IS NULL`, name,
	).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var m map[string]int
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	// JSON key 只能是字串，轉為 int key
	result := make(map[int]int, len(m))
	for k, v := range m {
		var oid int
		if _, err := fmt.Sscanf(k, "%d", &oid); err == nil {
			result[oid] = v
		}
	}
	return result, nil
}

// ClearPartner 解除離線角色的婚姻；只在對方仍與 partnerID 結婚時更動。
// Java: CharacterTable.updatePartnerId
func (r *CharacterRepo) ClearPartner(ctx context.Context, charID, partnerID int32) error {
	_, err := r.db.Pool.Exec(ctx,
		`UPDATE characters SET partner_id = 0 WHERE id = $1 AND partner_id = $2`,
		charID, partnerID,
	)
	return err
}

// SaveMapTimes 儲存角色的限時地圖已使用時間（JSONB）。
func (r *CharacterRepo) SaveMapTimes(ctx context.Context, name string, mapTimes map[int]int) error {
	return r.saveJSON(ctx, saveMapTimesSQL, name, mapTimes) // 整數的 key 會轉成 JSON 要求的字串
}

// ResetAllMapTimes 每日重置所有角色的限時地圖時間。
// Java: ServerResetMapTimer.ResetTimingMap() 的 DB 部分。
func (r *CharacterRepo) ResetAllMapTimes(ctx context.Context) error {
	_, err := r.db.Pool.Exec(ctx,
		`UPDATE characters SET map_times = '{}' WHERE deleted_at IS NULL AND map_times != '{}'`)
	return err
}

func (r *CharacterRepo) LoadByName(ctx context.Context, name string) (*CharacterRow, error) {
	c := &CharacterRow{}
	err := r.db.Pool.QueryRow(ctx,
		`SELECT id, account_name, name, class_type, sex, class_id,
		        str, dex, con, wis, cha, intel,
		        level, exp, hp, mp, max_hp, max_mp, ac,
		        x, y, map_id, heading,
		        lawful, title, clan_id, clan_name, clan_rank,
		        pk_count, karma, bonus_stats, elixir_stats, partner_id,
		        food, high_level, access_level, birthday, deleted_at, exp_res, elf_attr,
		        hell_time, home_town_id, contribution, town_pay, initial_stats, last_pk, last_elf_pk
		 FROM characters WHERE name = $1 AND deleted_at IS NULL`, name,
	).Scan(
		&c.ID, &c.AccountName, &c.Name, &c.ClassType, &c.Sex, &c.ClassID,
		&c.Str, &c.Dex, &c.Con, &c.Wis, &c.Cha, &c.Intel,
		&c.Level, &c.Exp, &c.HP, &c.MP, &c.MaxHP, &c.MaxMP, &c.AC,
		&c.X, &c.Y, &c.MapID, &c.Heading,
		&c.Lawful, &c.Title, &c.ClanID, &c.ClanName, &c.ClanRank,
		&c.PKCount, &c.Karma, &c.BonusStats, &c.ElixirStats, &c.PartnerID,
		&c.Food, &c.HighLevel, &c.AccessLevel, &c.Birthday, &c.DeletedAt, &c.ExpRes, &c.ElfAttr,
		&c.HellTime, &c.HomeTownID, &c.Contribution, &c.TownPay, &c.InitialStats, &c.LastPK, &c.LastElfPK,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return c, nil
}
