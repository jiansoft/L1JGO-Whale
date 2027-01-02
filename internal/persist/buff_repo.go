package persist

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// BuffRow represents a single active buff persisted for a character.
type BuffRow struct {
	CharID        int32
	SkillID       int32
	RemainingTime int   // seconds
	PolyID        int32 // polymorph GFX (only for skill_id=67)
	DeltaAC       int16
	DeltaStr      int16
	DeltaDex      int16
	DeltaCon      int16
	DeltaWis      int16
	DeltaIntel    int16
	DeltaCha      int16
	DeltaMaxHP    int32
	DeltaMaxMP    int32
	DeltaHitMod   int16
	DeltaDmgMod   int16
	DeltaSP       int16
	DeltaMR       int16
	DeltaHPR      int16
	DeltaMPR      int16
	DeltaBowHit   int16
	DeltaBowDmg   int16
	DeltaFireRes  int16
	DeltaWaterRes int16
	DeltaWindRes  int16
	DeltaEarthRes int16
	DeltaDodge    int16
	SetMoveSpeed  byte
	SetBraveSpeed byte
}

// BuffRepo handles persistence of character active buffs.
type BuffRepo struct {
	db *DB
}

// NewBuffRepo creates a new BuffRepo.
func NewBuffRepo(db *DB) *BuffRepo {
	return &BuffRepo{db: db}
}

// LoadByCharID returns all persisted buffs for a character.
func (r *BuffRepo) LoadByCharID(ctx context.Context, charID int32) ([]BuffRow, error) {
	return collect(ctx, r.db.Pool, func(b *BuffRow) []any {
		return []any{
			&b.CharID, &b.SkillID, &b.RemainingTime, &b.PolyID,
			&b.DeltaAC, &b.DeltaStr, &b.DeltaDex, &b.DeltaCon, &b.DeltaWis, &b.DeltaIntel, &b.DeltaCha,
			&b.DeltaMaxHP, &b.DeltaMaxMP, &b.DeltaHitMod, &b.DeltaDmgMod,
			&b.DeltaSP, &b.DeltaMR, &b.DeltaHPR, &b.DeltaMPR,
			&b.DeltaBowHit, &b.DeltaBowDmg,
			&b.DeltaFireRes, &b.DeltaWaterRes, &b.DeltaWindRes, &b.DeltaEarthRes,
			&b.DeltaDodge, &b.SetMoveSpeed, &b.SetBraveSpeed,
		}
	},
		`SELECT char_id, skill_id, remaining_time, poly_id,
		        delta_ac, delta_str, delta_dex, delta_con, delta_wis, delta_intel, delta_cha,
		        delta_max_hp, delta_max_mp, delta_hit_mod, delta_dmg_mod,
		        delta_sp, delta_mr, delta_hpr, delta_mpr,
		        delta_bow_hit, delta_bow_dmg,
		        delta_fire_res, delta_water_res, delta_wind_res, delta_earth_res,
		        delta_dodge, set_move_speed, set_brave_speed
		 FROM character_buffs WHERE char_id = $1`, charID)
}

// SaveBuffs persists all active buffs for a character (replaces existing).
func (r *BuffRepo) SaveBuffs(ctx context.Context, charID int32, buffs []BuffRow) error {
	batch := &pgx.Batch{}
	queueBuffs(batch, charID, buffs)
	return r.db.Pool.SendBatch(ctx, batch).Close() // 一次送出的語句是同一個交易
}

// queueBuffs 刪掉已經沒有的 buff，其他的更新或新增。還在身上的只改原本那一列，不用連索引都重寫。
func queueBuffs(batch *pgx.Batch, charID int32, buffs []BuffRow) {
	held := make([]int32, len(buffs))
	for i := range buffs {
		held[i] = buffs[i].SkillID
	}
	batch.Queue(`DELETE FROM character_buffs WHERE char_id = $1 AND skill_id <> ALL($2)`, charID, held)
	for i := range buffs {
		b := &buffs[i]
		batch.Queue(
			`INSERT INTO character_buffs (
				char_id, skill_id, remaining_time, poly_id,
				delta_ac, delta_str, delta_dex, delta_con, delta_wis, delta_intel, delta_cha,
				delta_max_hp, delta_max_mp, delta_hit_mod, delta_dmg_mod,
				delta_sp, delta_mr, delta_hpr, delta_mpr,
				delta_bow_hit, delta_bow_dmg,
				delta_fire_res, delta_water_res, delta_wind_res, delta_earth_res,
				delta_dodge, set_move_speed, set_brave_speed
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28)
			ON CONFLICT (char_id, skill_id) DO UPDATE SET
				remaining_time = EXCLUDED.remaining_time, poly_id = EXCLUDED.poly_id, delta_ac = EXCLUDED.delta_ac, delta_str = EXCLUDED.delta_str,
				delta_dex = EXCLUDED.delta_dex, delta_con = EXCLUDED.delta_con, delta_wis = EXCLUDED.delta_wis, delta_intel = EXCLUDED.delta_intel,
				delta_cha = EXCLUDED.delta_cha, delta_max_hp = EXCLUDED.delta_max_hp, delta_max_mp = EXCLUDED.delta_max_mp, delta_hit_mod = EXCLUDED.delta_hit_mod,
				delta_dmg_mod = EXCLUDED.delta_dmg_mod, delta_sp = EXCLUDED.delta_sp, delta_mr = EXCLUDED.delta_mr, delta_hpr = EXCLUDED.delta_hpr,
				delta_mpr = EXCLUDED.delta_mpr, delta_bow_hit = EXCLUDED.delta_bow_hit, delta_bow_dmg = EXCLUDED.delta_bow_dmg, delta_fire_res = EXCLUDED.delta_fire_res,
				delta_water_res = EXCLUDED.delta_water_res, delta_wind_res = EXCLUDED.delta_wind_res, delta_earth_res = EXCLUDED.delta_earth_res, delta_dodge = EXCLUDED.delta_dodge,
				set_move_speed = EXCLUDED.set_move_speed, set_brave_speed = EXCLUDED.set_brave_speed`,
			charID, b.SkillID, b.RemainingTime, b.PolyID,
			b.DeltaAC, b.DeltaStr, b.DeltaDex, b.DeltaCon, b.DeltaWis, b.DeltaIntel, b.DeltaCha,
			b.DeltaMaxHP, b.DeltaMaxMP, b.DeltaHitMod, b.DeltaDmgMod,
			b.DeltaSP, b.DeltaMR, b.DeltaHPR, b.DeltaMPR,
			b.DeltaBowHit, b.DeltaBowDmg,
			b.DeltaFireRes, b.DeltaWaterRes, b.DeltaWindRes, b.DeltaEarthRes,
			b.DeltaDodge, b.SetMoveSpeed, b.SetBraveSpeed,
		)
	}
}
