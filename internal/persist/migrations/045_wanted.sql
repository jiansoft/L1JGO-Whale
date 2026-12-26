-- +goose Up
-- 上次殺害無辜玩家、同族妖精的時間（l1j-tw characters.LastPk、LastPkForElf），24 小時內被警衛或守護神追殺；NULL 是沒有。
ALTER TABLE characters ADD COLUMN last_pk     TIMESTAMPTZ;
ALTER TABLE characters ADD COLUMN last_elf_pk TIMESTAMPTZ;

-- +goose Down
ALTER TABLE characters DROP COLUMN last_elf_pk;
ALTER TABLE characters DROP COLUMN last_pk;
