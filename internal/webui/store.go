package webui

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// store 是唯讀資料存取層。連線層級即強制 read only，避免任何寫入。
// 刻意不查 password_hash、warehouse_password 與登入 IP。
type store struct{ pool *pgxpool.Pool }

func newStore(ctx context.Context, dsn string) (*store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	cfg.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	return &store{pool: pool}, err
}

func queryAll[T any](ctx context.Context, s *store, sql string, args ...any) ([]T, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[T])
}

type serverStats struct {
	Accounts, OnlineAccounts, Banned, Characters, Clans, Items, Pets int64
	Adena, WarehouseAdena                                            int64
	DBSize                                                           string
}

const adenaItemID = 40308

func (s *store) stats(ctx context.Context) (serverStats, error) {
	var v serverStats
	err := s.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM accounts),
		(SELECT count(*) FROM accounts WHERE online),
		(SELECT count(*) FROM accounts WHERE banned),
		(SELECT count(*) FROM characters WHERE deleted_at IS NULL),
		(SELECT count(*) FROM clans),
		(SELECT count(*) FROM character_items),
		(SELECT count(*) FROM character_pets),
		(SELECT COALESCE(sum(i.count),0)::bigint FROM character_items i JOIN characters c ON c.id = i.char_id
		  WHERE i.item_id = $1 AND c.deleted_at IS NULL),
		(SELECT COALESCE(sum(count),0)::bigint FROM warehouse_items WHERE item_id = $1),
		pg_size_pretty(pg_database_size(current_database()))`, adenaItemID).
		Scan(&v.Accounts, &v.OnlineAccounts, &v.Banned, &v.Characters, &v.Clans, &v.Items, &v.Pets,
			&v.Adena, &v.WarehouseAdena, &v.DBSize)
	return v, err
}

type countRow struct {
	Key   int32
	Count int64
}

func (s *store) classCounts(ctx context.Context) ([]countRow, error) {
	return queryAll[countRow](ctx, s, `SELECT class_type::int, count(*) FROM characters
		WHERE deleted_at IS NULL GROUP BY 1 ORDER BY 1`)
}

func (s *store) levelCounts(ctx context.Context) ([]countRow, error) {
	return queryAll[countRow](ctx, s, `SELECT (level/10*10)::int, count(*) FROM characters
		WHERE deleted_at IS NULL GROUP BY 1 ORDER BY 1`)
}

type charSummary struct {
	ID                             int32
	Name                           string
	Account                        string
	ClassType                      int16
	Level                          int16
	Exp                            int64
	Str, Dex, Con, Wis, Intel, Cha int16
	MapID                          int16
	ClanName                       string
	Online                         bool
}

const defaultCharOrder = "a.online DESC, c.level DESC, c.exp DESC, c.id"

// charSortSpec 描述角色名冊欄位的可排序設定；SQL ORDER BY 僅接受白名單欄位與 ASC/DESC。
type charSortSpec struct {
	Key        string
	Label      string
	Right      bool
	DefaultDir string // 首次點選此欄位時的排序方向
	orderBy    func(dir string) string
}

var charSortCols = []charSortSpec{
	{Key: "name", Label: "角色", DefaultDir: "asc", orderBy: func(d string) string { return "c.name " + d + ", c.id" }},
	{Key: "account", Label: "帳號", DefaultDir: "asc", orderBy: func(d string) string { return "c.account_name " + d + ", c.id" }},
	{Key: "class", Label: "職業", DefaultDir: "asc", orderBy: func(d string) string { return "c.class_type " + d + ", c.level DESC, c.exp DESC, c.id" }},
	{Key: "level", Label: "等級", Right: true, DefaultDir: "desc", orderBy: func(d string) string { return "c.level " + d + ", c.exp " + d + ", c.id" }},
	{Key: "exp", Label: "經驗值", Right: true, DefaultDir: "desc", orderBy: func(d string) string { return "c.exp " + d + ", c.id" }},
	{Key: "str", Label: "力量", Right: true, DefaultDir: "desc", orderBy: func(d string) string { return "c.str " + d + ", c.level DESC, c.exp DESC, c.id" }},
	{Key: "dex", Label: "敏捷", Right: true, DefaultDir: "desc", orderBy: func(d string) string { return "c.dex " + d + ", c.level DESC, c.exp DESC, c.id" }},
	{Key: "con", Label: "體質", Right: true, DefaultDir: "desc", orderBy: func(d string) string { return "c.con " + d + ", c.level DESC, c.exp DESC, c.id" }},
	{Key: "wis", Label: "精神", Right: true, DefaultDir: "desc", orderBy: func(d string) string { return "c.wis " + d + ", c.level DESC, c.exp DESC, c.id" }},
	{Key: "intel", Label: "智力", Right: true, DefaultDir: "desc", orderBy: func(d string) string { return "c.intel " + d + ", c.level DESC, c.exp DESC, c.id" }},
	{Key: "cha", Label: "魅力", Right: true, DefaultDir: "desc", orderBy: func(d string) string { return "c.cha " + d + ", c.level DESC, c.exp DESC, c.id" }},
	{Key: "map", Label: "所在地圖", DefaultDir: "asc", orderBy: func(d string) string { return "c.map_id " + d + ", c.level DESC, c.exp DESC, c.id" }},
	{Key: "clan", Label: "血盟", DefaultDir: "asc", orderBy: func(d string) string { return "c.clan_name " + d + ", c.level DESC, c.exp DESC, c.id" }},
	{Key: "online", Label: "狀態", DefaultDir: "desc", orderBy: func(d string) string { return "a.online " + d + ", c.level DESC, c.exp DESC, c.id" }},
}

func normalizeSort(cols []charSortSpec, sortKey, dir, fallbackOrder string) (key, normDir, orderBy string) {
	for _, col := range cols {
		if col.Key != sortKey {
			continue
		}
		switch dir {
		case "asc":
			return col.Key, "asc", col.orderBy("ASC")
		case "desc":
			return col.Key, "desc", col.orderBy("DESC")
		default:
			if col.DefaultDir == "asc" {
				return col.Key, "asc", col.orderBy("ASC")
			}
			return col.Key, "desc", col.orderBy("DESC")
		}
	}
	return "", "", fallbackOrder
}

// normalizeCharSort 將查詢參數轉成合法的排序欄位、方向與 SQL ORDER BY 片段。
func normalizeCharSort(sortKey, dir string) (key, normDir, orderBy string) {
	return normalizeSort(charSortCols, sortKey, dir, defaultCharOrder)
}

func (s *store) characterCount(ctx context.Context, q string) (int, error) {
	var total int
	err := s.pool.QueryRow(ctx, `SELECT count(*)::int
		FROM characters c
		WHERE c.deleted_at IS NULL
		  AND ($1 = '' OR strpos(lower(c.name), lower($1)) > 0 OR strpos(lower(c.account_name), lower($1)) > 0)`, q).
		Scan(&total)
	return total, err
}

// characters 依帳號 online 旗標把「可能在線」的角色排前面；指定 sortKey/sortDir 時改依對應欄位排序。
// 資料庫沒有角色層級的上線旗標，只能標示帳號在線。
func (s *store) characters(ctx context.Context, q, sortKey, sortDir string, limit, offset int) ([]charSummary, error) {
	_, _, orderBy := normalizeCharSort(sortKey, sortDir)
	return queryAll[charSummary](ctx, s, `SELECT c.id, c.name, c.account_name, c.class_type, c.level, c.exp,
			c.str, c.dex, c.con, c.wis, c.intel, c.cha,
			c.map_id, c.clan_name, a.online
		FROM characters c JOIN accounts a ON a.name = c.account_name
		WHERE c.deleted_at IS NULL
		  AND ($1 = '' OR strpos(lower(c.name), lower($1)) > 0 OR strpos(lower(c.account_name), lower($1)) > 0)
		ORDER BY `+orderBy+`
		LIMIT $2 OFFSET $3`, q, limit, offset)
}

type character struct {
	ID                             int32
	Name, Account                  string
	ClassType, Sex                 int16
	Level                          int16
	Exp                            int64
	HP, MP, MaxHP, MaxMP           int32
	Str, Dex, Con, Wis, Intel, Cha int16
	BonusStats, ElixirStats        int16
	X, Y                           int32
	MapID                          int16
	Lawful                         int32
	Title, ClanName                string
	PKCount, Karma                 int32
	Food                           int16
	Online, Banned                 bool
	CreatedAt                      time.Time
	LastActive                     *time.Time
	KnownSpells                    []byte
	InitialStats                   []int16
}

func (s *store) character(ctx context.Context, id int32) (character, error) {
	rows, err := s.pool.Query(ctx, `SELECT c.id, c.name, c.account_name, c.class_type, c.sex, c.level, c.exp,
			c.hp, c.mp, c.max_hp, c.max_mp, c.str, c.dex, c.con, c.wis, c.intel, c.cha,
			c.bonus_stats, c.elixir_stats, c.x, c.y, c.map_id, c.lawful, COALESCE(c.title,''), c.clan_name,
			c.pk_count, c.karma, c.food, a.online, a.banned, c.created_at, a.last_active,
			COALESCE(c.known_spells, '[]'::jsonb), c.initial_stats
		FROM characters c JOIN accounts a ON a.name = c.account_name
		WHERE c.id = $1 AND c.deleted_at IS NULL`, id)
	if err != nil {
		return character{}, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[character])
}

func (c character) spellIDs() []int32 {
	var ids []int32
	if err := json.Unmarshal(c.KnownSpells, &ids); err != nil {
		return nil
	}
	return ids
}

type itemRow struct {
	ID         int32 // character_items.id（刪除背包道具用）
	ItemID     int32
	Count      int32
	Enchant    int16
	Bless      int16
	Equipped   bool
	Identified bool
	Slot       int16
	Durability int16
	Charge     int16
	AttrKind   int16
	AttrLevel  int16
}

func (s *store) inventory(ctx context.Context, charID int32) ([]itemRow, error) {
	return queryAll[itemRow](ctx, s, `SELECT id, item_id, count, enchant_lvl, bless, equipped, identified, equip_slot,
			durability, charge_count, attr_enchant_kind, attr_enchant_level
		FROM character_items WHERE char_id = $1 ORDER BY item_id, id`, charID)
}

type warehouseRow struct {
	ID         int32
	Type       int16
	CharName   string
	ItemID     int32
	Count      int32
	Enchant    int16
	Bless      int16
	Identified bool
}

// warehouse 回傳帳號的個人（3）與精靈（4）倉庫；血盟倉庫屬於血盟，不在角色頁列出。
func (s *store) warehouse(ctx context.Context, account string) ([]warehouseRow, error) {
	return queryAll[warehouseRow](ctx, s, `SELECT id, wh_type, char_name, item_id, count, enchant_lvl, bless, identified
		FROM warehouse_items WHERE account_name = $1 AND wh_type IN (3, 4) ORDER BY wh_type, item_id, id`, account)
}

type buffRow struct {
	SkillID                            int32
	Remaining, PolyID                  int32
	AC, Str, Dex, Con, Wis, Intel, Cha int16
	MaxHP, MaxMP                       int32
	Hit, Dmg, SP, MR                   int16
}

func (s *store) buffs(ctx context.Context, charID int32) ([]buffRow, error) {
	return queryAll[buffRow](ctx, s, `SELECT skill_id, remaining_time, poly_id,
			delta_ac, delta_str, delta_dex, delta_con, delta_wis, delta_intel, delta_cha,
			delta_max_hp, delta_max_mp, delta_hit_mod, delta_dmg_mod, delta_sp, delta_mr
		FROM character_buffs WHERE char_id = $1 ORDER BY skill_id`, charID)
}

type questRow struct {
	QuestID, Step int32
	Status        int16
	Kills, Items  int32
}

func (s *store) quests(ctx context.Context, charID int32) ([]questRow, error) {
	return queryAll[questRow](ctx, s, `SELECT quest_id, step, status, kill_count, item_count
		FROM character_quests WHERE char_id = $1 ORDER BY quest_id`, charID)
}

type petRow struct {
	Name      string
	NpcID     int32
	Level     int16
	HP, MaxHP int32
	MP, MaxMP int32
	Exp       int32
}

// pets 透過背包中的項圈（obj_id）找出角色持有的寵物。
func (s *store) pets(ctx context.Context, charID int32) ([]petRow, error) {
	return queryAll[petRow](ctx, s, `SELECT p.name, p.npc_id, p.level, p.hp, p.hpmax, p.mp, p.mpmax, p.exp
		FROM character_pets p JOIN character_items i ON i.obj_id = p.item_obj_id
		WHERE i.char_id = $1 ORDER BY p.level DESC`, charID)
}

type clanRow struct {
	ID      int32
	Name    string
	Leader  string
	Castle  int32
	House   int32
	Members int64
}

func (s *store) clans(ctx context.Context) ([]clanRow, error) {
	return queryAll[clanRow](ctx, s, `SELECT c.clan_id, c.clan_name, c.leader_name, c.has_castle, c.has_house,
			(SELECT count(*) FROM clan_members m WHERE m.clan_id = c.clan_id)
		FROM clans c ORDER BY 6 DESC, c.clan_name`)
}

func (s *store) clan(ctx context.Context, id int32) (clanRow, error) {
	rows, err := s.pool.Query(ctx, `SELECT c.clan_id, c.clan_name, c.leader_name, c.has_castle, c.has_house,
			(SELECT count(*) FROM clan_members m WHERE m.clan_id = c.clan_id)
		FROM clans c WHERE c.clan_id = $1`, id)
	if err != nil {
		return clanRow{}, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[clanRow])
}

type clanMemberRow struct {
	ID        int32
	Name      string
	Account   string
	ClassType int16
	Level     int16
	Exp       int64
	MapID     int16
	Rank      int16
	Online    bool
}

const clanRankPriorityExpr = `CASE m.rank
	WHEN 10 THEN 0
	WHEN 4  THEN 0
	WHEN 3  THEN 1
	WHEN 9  THEN 2
	WHEN 6  THEN 2
	WHEN 7  THEN 3
	WHEN 2  THEN 3
	WHEN 8  THEN 4
	WHEN 5  THEN 4
	ELSE 5
END`

const defaultClanMemberOrder = clanRankPriorityExpr + ", a.online DESC, c.level DESC, c.exp DESC, c.id"

var clanMemberSortCols = []charSortSpec{
	{Key: "name", Label: "角色", DefaultDir: "asc", orderBy: func(d string) string { return "c.name " + d + ", c.id" }},
	{Key: "rank", Label: "階級", DefaultDir: "asc", orderBy: func(d string) string {
		return clanRankPriorityExpr + " " + d + ", a.online DESC, c.level DESC, c.exp DESC, c.id"
	}},
	{Key: "account", Label: "帳號", DefaultDir: "asc", orderBy: func(d string) string { return "c.account_name " + d + ", c.id" }},
	{Key: "class", Label: "職業", DefaultDir: "asc", orderBy: func(d string) string { return "c.class_type " + d + ", c.level DESC, c.exp DESC, c.id" }},
	{Key: "level", Label: "等級", Right: true, DefaultDir: "desc", orderBy: func(d string) string { return "c.level " + d + ", c.exp " + d + ", c.id" }},
	{Key: "exp", Label: "經驗值", Right: true, DefaultDir: "desc", orderBy: func(d string) string { return "c.exp " + d + ", c.id" }},
	{Key: "map", Label: "所在地圖", DefaultDir: "asc", orderBy: func(d string) string { return "c.map_id " + d + ", c.level DESC, c.exp DESC, c.id" }},
	{Key: "online", Label: "狀態", DefaultDir: "desc", orderBy: func(d string) string { return "a.online " + d + ", c.level DESC, c.exp DESC, c.id" }},
}

func normalizeClanMemberSort(sortKey, dir string) (key, normDir, orderBy string) {
	return normalizeSort(clanMemberSortCols, sortKey, dir, defaultClanMemberOrder)
}

func (s *store) clanMemberCounts(ctx context.Context, clanID int32) (total, online int, err error) {
	err = s.pool.QueryRow(ctx, `SELECT count(*)::int, count(*) FILTER (WHERE a.online)::int
		FROM clan_members m
		JOIN characters c ON c.id = m.char_id
		JOIN accounts a ON a.name = c.account_name
		WHERE m.clan_id = $1 AND c.deleted_at IS NULL`, clanID).
		Scan(&total, &online)
	return total, online, err
}

func (s *store) clanMembers(ctx context.Context, clanID int32, sortKey, sortDir string, limit, offset int) ([]clanMemberRow, error) {
	_, _, orderBy := normalizeClanMemberSort(sortKey, sortDir)
	return queryAll[clanMemberRow](ctx, s, `SELECT c.id, c.name, c.account_name, c.class_type, c.level, c.exp,
			c.map_id, m.rank, a.online
		FROM clan_members m
		JOIN characters c ON c.id = m.char_id
		JOIN accounts a ON a.name = c.account_name
		WHERE m.clan_id = $1 AND c.deleted_at IS NULL
		ORDER BY `+orderBy+`
		LIMIT $2 OFFSET $3`, clanID, limit, offset)
}
