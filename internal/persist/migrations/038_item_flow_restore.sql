-- +goose Up
-- 038: 從管理網頁補回道具時，在流向紀錄標記時間，同一筆只能補回一次

ALTER TABLE item_flow ADD COLUMN restored_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE item_flow DROP COLUMN restored_at;
