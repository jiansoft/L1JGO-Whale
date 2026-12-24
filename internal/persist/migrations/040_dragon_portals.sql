-- +goose Up

-- 進行中的屠龍副本與隱匿的巨龍谷入口，伺服器重啟後用來重新開門。
-- slot 0～5 安塔瑞斯、6～11 法利昂、12 隱匿的巨龍谷入口；stage 是已打倒幾個階段的龍。
CREATE TABLE IF NOT EXISTS dragon_portals (
    slot       SMALLINT PRIMARY KEY,
    stage      SMALLINT NOT NULL DEFAULT 0,
    x          INTEGER NOT NULL,
    y          INTEGER NOT NULL,
    map_id     SMALLINT NOT NULL,
    heading    SMALLINT NOT NULL DEFAULT 0,
    expires_at TIMESTAMPTZ NOT NULL
);

-- +goose Down

DROP TABLE IF EXISTS dragon_portals;
