package persist

import "context"

// ClanListing 是一筆血盟推薦登錄。
type ClanListing struct {
	ClanName string
	Text     string // 血盟介紹文
	Type     int    // 0=戰鬥, 1=狩獵, 2=友好
}

// ClanApply 是一筆加入血盟的申請。
type ClanApply struct {
	PCName   string
	PCObjID  int32
	ClanName string
	ClanID   int32
}

// ClanMatchingRepo 血盟推薦持久化操作。
type ClanMatchingRepo struct {
	db *DB
}

// NewClanMatchingRepo 建構血盟推薦 repo。
func NewClanMatchingRepo(db *DB) *ClanMatchingRepo {
	return &ClanMatchingRepo{db: db}
}

// LoadAll 載入仍存在的血盟的登錄與申請。
func (r *ClanMatchingRepo) LoadAll(ctx context.Context) ([]ClanListing, []ClanApply, error) {
	rows, err := r.db.Pool.Query(ctx,
		`SELECT l.clanname, l.text, l.type FROM clan_matching_list l
		 JOIN clans c ON c.clan_name = l.clanname ORDER BY l.clanname`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var listings []ClanListing
	for rows.Next() {
		var l ClanListing
		if err := rows.Scan(&l.ClanName, &l.Text, &l.Type); err != nil {
			return nil, nil, err
		}
		listings = append(listings, l)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	rows, err = r.db.Pool.Query(ctx,
		`SELECT a.pc_name, a.pc_objid, c.clan_name, a.clan_id FROM clan_matching_apclist a
		 JOIN clans c ON c.clan_id = a.clan_id ORDER BY a.id`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var applies []ClanApply
	for rows.Next() {
		var a ClanApply
		if err := rows.Scan(&a.PCName, &a.PCObjID, &a.ClanName, &a.ClanID); err != nil {
			return nil, nil, err
		}
		applies = append(applies, a)
	}
	return listings, applies, rows.Err()
}

// SaveListing 新增或修改血盟登錄。
func (r *ClanMatchingRepo) SaveListing(ctx context.Context, l *ClanListing) error {
	_, err := r.db.Pool.Exec(ctx,
		`INSERT INTO clan_matching_list (clanname, text, type) VALUES ($1, $2, $3)
		 ON CONFLICT (clanname) DO UPDATE SET text = $2, type = $3`,
		l.ClanName, l.Text, l.Type)
	return err
}

// DeleteListing 取消血盟登錄。
func (r *ClanMatchingRepo) DeleteListing(ctx context.Context, clanName string) error {
	_, err := r.db.Pool.Exec(ctx, `DELETE FROM clan_matching_list WHERE clanname = $1`, clanName)
	return err
}

// SaveApply 新增一筆申請，重複申請時不變。
func (r *ClanMatchingRepo) SaveApply(ctx context.Context, a *ClanApply) error {
	_, err := r.db.Pool.Exec(ctx,
		`INSERT INTO clan_matching_apclist (pc_name, pc_objid, clan_name, clan_id) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (clan_id, pc_objid) DO NOTHING`,
		a.PCName, a.PCObjID, a.ClanName, a.ClanID)
	return err
}

// DeleteApplies 刪除申請：clanID 為 0 代表該角色的全部申請，pcObjID 為 0 代表該血盟收到的全部申請。
func (r *ClanMatchingRepo) DeleteApplies(ctx context.Context, clanID, pcObjID int32) error {
	_, err := r.db.Pool.Exec(ctx,
		`DELETE FROM clan_matching_apclist
		 WHERE ($1::int = 0 OR clan_id = $1) AND ($2::int = 0 OR pc_objid = $2) AND ($1 <> 0 OR $2 <> 0)`,
		clanID, pcObjID)
	return err
}
