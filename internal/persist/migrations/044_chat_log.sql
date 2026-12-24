-- +goose Up

-- 聊天紀錄（設定檔 [chat_log]，預設關閉）
CREATE TABLE chat_log (
    id           BIGSERIAL PRIMARY KEY,
    created_at   TIMESTAMPTZ NOT NULL,
    account_name TEXT        NOT NULL,
    char_id      INT         NOT NULL,
    char_name    TEXT        NOT NULL,
    clan_name    TEXT        NOT NULL DEFAULT '',
    channel      SMALLINT    NOT NULL,             -- 0 一般、1 密語、2 大喊、3 世界、4 血盟、11 隊伍、12 交易、13 幹部、15 聯盟、17 盟主公告
    target_name  TEXT        NOT NULL DEFAULT '',  -- 密語的對象
    map_id       INT         NOT NULL,
    x            INT         NOT NULL,
    y            INT         NOT NULL,
    text         TEXT        NOT NULL
);

CREATE INDEX idx_chat_log_char ON chat_log (char_name, created_at);
CREATE INDEX idx_chat_log_time ON chat_log (created_at);

-- +goose Down

DROP TABLE chat_log;
