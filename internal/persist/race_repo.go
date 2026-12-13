package persist

import "context"

// RaceRound 食人妖精賽跑一場的結果。
type RaceRound struct {
	Round    int32
	Winner   int16 // 優勝選手編號（1–20），0 = 未完成
	Payout   int32 // 押中優勝者的彩券每張派彩
	Finished bool
}

// RaceRepo 食人妖精賽跑場次紀錄。
type RaceRepo struct {
	db *DB
}

func NewRaceRepo(db *DB) *RaceRepo {
	return &RaceRepo{db: db}
}

// LoadAll 載入所有場次。
func (r *RaceRepo) LoadAll(ctx context.Context) ([]RaceRound, error) {
	rows, err := r.db.Pool.Query(ctx, `SELECT round, winner, payout, finished FROM race_rounds`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []RaceRound
	for rows.Next() {
		var rr RaceRound
		if err := rows.Scan(&rr.Round, &rr.Winner, &rr.Payout, &rr.Finished); err != nil {
			return nil, err
		}
		result = append(result, rr)
	}
	return result, rows.Err()
}

// Start 記錄新的一場開始販售彩券。
func (r *RaceRepo) Start(ctx context.Context, round int32) error {
	_, err := r.db.Pool.Exec(ctx,
		`INSERT INTO race_rounds (round) VALUES ($1) ON CONFLICT (round) DO NOTHING`, round)
	return err
}

// Finish 記錄優勝者與派彩。
func (r *RaceRepo) Finish(ctx context.Context, round int32, winner int16, payout int32) error {
	_, err := r.db.Pool.Exec(ctx,
		`UPDATE race_rounds SET winner = $2, payout = $3, finished = TRUE WHERE round = $1`,
		round, winner, payout)
	return err
}
