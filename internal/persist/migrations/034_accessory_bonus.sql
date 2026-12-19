-- +goose Up

-- 飾品強化卷軸累積的個別加成（Java: character_items.earth_mr/fire_mr/water_mr/wind_mr/hpr/mpr/add_hp/add_mp/m_def/add_sp）。
-- 依序為：地、火、水、風 MR、HPR、MPR、HP、MP、魔防、SP；空陣列表示沒有加成。
ALTER TABLE character_items
    ADD COLUMN IF NOT EXISTS acc_bonus SMALLINT[] NOT NULL DEFAULT '{}';
ALTER TABLE warehouse_items
    ADD COLUMN IF NOT EXISTS acc_bonus SMALLINT[] NOT NULL DEFAULT '{}';

-- +goose Down

ALTER TABLE character_items DROP COLUMN IF EXISTS acc_bonus;
ALTER TABLE warehouse_items DROP COLUMN IF EXISTS acc_bonus;
