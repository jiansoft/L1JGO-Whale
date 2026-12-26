-- +goose Up
-- 046: 寵物飽食度 0～100（Java: pets.food）；沒有紀錄的寵物從 50 開始

ALTER TABLE character_pets ADD COLUMN IF NOT EXISTS food SMALLINT NOT NULL DEFAULT 50;

-- +goose Down
ALTER TABLE character_pets DROP COLUMN IF EXISTS food;
