-- +goose Up
-- 048: 道具流向紀錄只照角色查詢、照編號補回；照道具編號與時間的索引沒有人用，
-- 卻佔了每天寫進硬碟的一大部分。

DROP INDEX IF EXISTS idx_item_flow_obj;
DROP INDEX IF EXISTS idx_item_flow_time;

-- +goose Down
CREATE INDEX idx_item_flow_obj  ON item_flow (obj_id);
CREATE INDEX idx_item_flow_time ON item_flow (created_at);
