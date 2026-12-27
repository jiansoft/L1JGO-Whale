-- +goose Up
-- 047: 道具流向紀錄按天（UTC）分開存，過期時整天丟掉。
-- 幾千人在線時一天有好幾百萬筆，用 DELETE 要刪很久，刪完的空間也不會還給磁碟。
-- 原本的資料不搬動，直接當成「到今天為止」的那一塊。

ALTER TABLE item_flow RENAME TO item_flow_until_now;
ALTER TABLE item_flow_until_now DROP CONSTRAINT item_flow_pkey;
ALTER INDEX idx_item_flow_char RENAME TO idx_item_flow_until_now_char;
ALTER INDEX idx_item_flow_obj RENAME TO idx_item_flow_until_now_obj;
ALTER INDEX idx_item_flow_time RENAME TO idx_item_flow_until_now_time;

CREATE TABLE item_flow (LIKE item_flow_until_now INCLUDING DEFAULTS) PARTITION BY RANGE (created_at);
ALTER SEQUENCE item_flow_id_seq OWNED BY item_flow.id;
ALTER TABLE item_flow ADD PRIMARY KEY (id, created_at);
CREATE INDEX idx_item_flow_char ON item_flow (char_id, created_at);
CREATE INDEX idx_item_flow_obj  ON item_flow (obj_id);
CREATE INDEX idx_item_flow_time ON item_flow (created_at);

-- 每一塊的名稱是它的最後一天，清除時只看名稱。
-- +goose StatementBegin
DO $$
DECLARE
    last_day DATE := (SELECT GREATEST(MAX(created_at), NOW()) AT TIME ZONE 'UTC' FROM item_flow_until_now)::date;
BEGIN
    EXECUTE format('ALTER TABLE item_flow_until_now RENAME TO %I', 'item_flow_p' || to_char(last_day, 'YYYYMMDD'));
    EXECUTE format('ALTER TABLE item_flow ATTACH PARTITION %I FOR VALUES FROM (MINVALUE) TO (%L)',
        'item_flow_p' || to_char(last_day, 'YYYYMMDD'), (last_day + 1)::text || ' 00:00:00+00');
END $$;
-- +goose StatementEnd

-- item_flow_open 準備好存放某一天（UTC）的地方；已經有了就不做事。寫入那一天的紀錄之前要先呼叫。
-- 先建表再掛上去：用 PARTITION OF 直接建立的話，備份正在讀 item_flow 時會一直等到備份結束。
-- +goose StatementBegin
CREATE FUNCTION item_flow_open(day DATE) RETURNS VOID LANGUAGE plpgsql AS $$
DECLARE
    part TEXT := 'item_flow_p' || to_char(day, 'YYYYMMDD');
BEGIN
    IF to_regclass(part) IS NULL THEN
        EXECUTE format('CREATE TABLE %I (LIKE item_flow INCLUDING DEFAULTS)', part);
        EXECUTE format('ALTER TABLE item_flow ATTACH PARTITION %I FOR VALUES FROM (%L) TO (%L)',
            part, day::text || ' 00:00:00+00', (day + 1)::text || ' 00:00:00+00');
    END IF;
EXCEPTION
    WHEN duplicate_table OR unique_violation THEN NULL; -- 遊戲伺服器和管理網頁同時要開同一天
    WHEN invalid_object_definition THEN NULL;           -- 那一天已經包含在別塊裡
END $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION item_flow_open(DATE);
ALTER TABLE item_flow RENAME TO item_flow_days;
ALTER TABLE item_flow_days DROP CONSTRAINT item_flow_pkey;
ALTER INDEX idx_item_flow_char RENAME TO idx_item_flow_days_char;
ALTER INDEX idx_item_flow_obj RENAME TO idx_item_flow_days_obj;
ALTER INDEX idx_item_flow_time RENAME TO idx_item_flow_days_time;
CREATE TABLE item_flow (LIKE item_flow_days INCLUDING DEFAULTS);
INSERT INTO item_flow SELECT * FROM item_flow_days;
ALTER SEQUENCE item_flow_id_seq OWNED BY item_flow.id;
DROP TABLE item_flow_days;
ALTER TABLE item_flow ADD CONSTRAINT item_flow_pkey PRIMARY KEY (id);
CREATE INDEX idx_item_flow_char ON item_flow (char_id, created_at);
CREATE INDEX idx_item_flow_obj  ON item_flow (obj_id);
CREATE INDEX idx_item_flow_time ON item_flow (created_at);
