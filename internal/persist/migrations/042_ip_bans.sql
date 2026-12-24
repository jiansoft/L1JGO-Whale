-- +goose Up

-- 封鎖的 IP：單一位址或整段（例如 1.2.3.0/24），連線時直接拒絕。
CREATE TABLE IF NOT EXISTS ip_bans (
    ip         CIDR PRIMARY KEY,
    reason     TEXT NOT NULL DEFAULT '',
    banned_by  TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- +goose Down

DROP TABLE IF EXISTS ip_bans;
