package persist

import "context"

// AllianceRow represents a row from the character_alliance table.
type AllianceRow struct {
	OrderID int32
	ClanIDs [4]int32
}

// AllianceRepo handles persistence for the character_alliance table.
type AllianceRepo struct {
	db *DB
}

func NewAllianceRepo(db *DB) *AllianceRepo {
	return &AllianceRepo{db: db}
}

// LoadAll loads all alliances from character_alliance. Called at server startup.
func (r *AllianceRepo) LoadAll(ctx context.Context) ([]AllianceRow, error) {
	rows, err := r.db.Pool.Query(ctx,
		`SELECT order_id, alliance_id1, alliance_id2, alliance_id3, alliance_id4
		 FROM character_alliance ORDER BY order_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []AllianceRow
	for rows.Next() {
		var a AllianceRow
		if err := rows.Scan(&a.OrderID, &a.ClanIDs[0], &a.ClanIDs[1], &a.ClanIDs[2], &a.ClanIDs[3]); err != nil {
			return nil, err
		}
		result = append(result, a)
	}
	return result, rows.Err()
}

// Create inserts a new alliance row and returns the DB-assigned order_id.
func (r *AllianceRepo) Create(ctx context.Context, clanIDs [4]int32) (int32, error) {
	var orderID int32
	err := r.db.Pool.QueryRow(ctx,
		`INSERT INTO character_alliance (alliance_id1, alliance_id2, alliance_id3, alliance_id4)
		 VALUES ($1, $2, $3, $4)
		 RETURNING order_id`,
		clanIDs[0], clanIDs[1], clanIDs[2], clanIDs[3],
	).Scan(&orderID)
	return orderID, err
}

// Update updates the clan IDs of an existing alliance row.
func (r *AllianceRepo) Update(ctx context.Context, orderID int32, clanIDs [4]int32) error {
	_, err := r.db.Pool.Exec(ctx,
		`UPDATE character_alliance
		 SET alliance_id1 = $2, alliance_id2 = $3, alliance_id3 = $4, alliance_id4 = $5
		 WHERE order_id = $1`,
		orderID, clanIDs[0], clanIDs[1], clanIDs[2], clanIDs[3],
	)
	return err
}

// Delete removes an alliance row.
func (r *AllianceRepo) Delete(ctx context.Context, orderID int32) error {
	_, err := r.db.Pool.Exec(ctx, `DELETE FROM character_alliance WHERE order_id = $1`, orderID)
	return err
}
