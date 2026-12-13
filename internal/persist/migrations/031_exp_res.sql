-- +goose Up

-- 死亡扣經驗後可找回的次數旗標（Java: characters.ExpRes）
ALTER TABLE characters
    ADD COLUMN IF NOT EXISTS exp_res SMALLINT NOT NULL DEFAULT 0;

-- +goose Down

ALTER TABLE characters
    DROP COLUMN IF EXISTS exp_res;
