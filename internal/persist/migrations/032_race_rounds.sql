-- +goose Up

-- 食人妖精賽跑每一場的結果（Java: race_ticket 表 item_obj_id=0 的場次紀錄）。
-- 開賽前寫入，finished=FALSE；有選手衝線時寫入優勝者與每張彩券的派彩。
-- 伺服器重啟時未完成的場次作廢，該場彩券以原價收回。
CREATE TABLE IF NOT EXISTS race_rounds (
    round      INTEGER PRIMARY KEY,
    winner     SMALLINT NOT NULL DEFAULT 0,
    payout     INTEGER NOT NULL DEFAULT 0,
    finished   BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down

DROP TABLE IF EXISTS race_rounds;
