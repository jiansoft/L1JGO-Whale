-- +goose Up
-- 建立角色（或用回憶蠟燭重置）時分配的力量、敏捷、體質、精神、魅力、智力；空陣列代表舊角色，沒有紀錄。
ALTER TABLE characters ADD COLUMN initial_stats SMALLINT[] NOT NULL DEFAULT '{}';

-- 對武器、盔甲施法的卷軸（40087、40074）以前發出時都標成祝福（0），改回一般（1）；封印中的多 128。
-- 真正的祝福卷軸是另外的編號 140087、140074。
UPDATE character_items SET bless = bless + 1 WHERE item_id IN (40074, 40087) AND bless IN (0, 128);
UPDATE warehouse_items SET bless = bless + 1 WHERE item_id IN (40074, 40087) AND bless IN (0, 128);

-- +goose Down
ALTER TABLE characters DROP COLUMN initial_stats;
