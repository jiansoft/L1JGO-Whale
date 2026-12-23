-- +goose Up
-- 037: 道具流向紀錄（背包每次增減的時間、原因與對象）

CREATE TABLE item_flow (
    id           BIGSERIAL PRIMARY KEY,
    created_at   TIMESTAMPTZ NOT NULL,
    char_id      INT         NOT NULL,
    char_name    TEXT        NOT NULL,
    obj_id       INT         NOT NULL,             -- 道具編號（character_items.obj_id）
    item_id      INT         NOT NULL,
    item_name    TEXT        NOT NULL,
    delta        BIGINT      NOT NULL,             -- 增減數量；0 代表只有強化值改變
    count_after  INT         NOT NULL,             -- 變動後剩餘數量
    enchant_from SMALLINT    NOT NULL DEFAULT 0,   -- 變動前強化值
    enchant_lvl  SMALLINT    NOT NULL DEFAULT 0,   -- 變動後強化值
    reason       TEXT        NOT NULL,
    other        TEXT        NOT NULL DEFAULT '',  -- 對象（交易對方、怪物等）
    map_id       INT         NOT NULL DEFAULT 0,
    x            INT         NOT NULL DEFAULT 0,
    y            INT         NOT NULL DEFAULT 0
);

CREATE INDEX idx_item_flow_char ON item_flow (char_id, created_at);
CREATE INDEX idx_item_flow_obj  ON item_flow (obj_id);
CREATE INDEX idx_item_flow_time ON item_flow (created_at);

-- +goose Down
DROP TABLE item_flow;
