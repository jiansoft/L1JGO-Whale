-- +goose Up
-- 039: 時限裝備的剩餘秒數（Java: character_items.remaining_time）；0 = 還沒開始計算

ALTER TABLE character_items ADD COLUMN IF NOT EXISTS remain_time INTEGER NOT NULL DEFAULT 0;
ALTER TABLE warehouse_items ADD COLUMN IF NOT EXISTS remain_time INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE character_items DROP COLUMN IF EXISTS remain_time;
ALTER TABLE warehouse_items DROP COLUMN IF EXISTS remain_time;
