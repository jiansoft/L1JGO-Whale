-- +goose Up
-- 036: 村莊居民制度與地獄刑期

CREATE TABLE towns (
    town_id               INT PRIMARY KEY,
    leader_id             INT         NOT NULL DEFAULT 0,
    leader_name           VARCHAR(50) NOT NULL DEFAULT '',
    tax_rate              INT         NOT NULL DEFAULT 0,
    tax_rate_reserved     INT         NOT NULL DEFAULT 0,
    sales_money           BIGINT      NOT NULL DEFAULT 0,
    sales_money_yesterday BIGINT      NOT NULL DEFAULT 0,
    town_tax              BIGINT      NOT NULL DEFAULT 0,
    town_fix_tax          BIGINT      NOT NULL DEFAULT 0
);

-- 初始資料同 Java town.sql
INSERT INTO towns (town_id, sales_money_yesterday, town_fix_tax) VALUES
    (1, 0, 14112), (2, 1500, 1658532), (3, 0, 1104804), (4, 0, 266), (5, 0, 59400),
    (6, 0, 296), (7, 0, 538414), (8, 0, 0), (9, 0, 19620), (10, 0, 38062);

ALTER TABLE characters ADD COLUMN home_town_id INT NOT NULL DEFAULT 0; -- 居住的村莊，-1 = 本月退出，下個月才能再登記
ALTER TABLE characters ADD COLUMN contribution INT NOT NULL DEFAULT 0; -- 本月貢獻度
ALTER TABLE characters ADD COLUMN town_pay     INT NOT NULL DEFAULT 0; -- 還沒領的福利金
ALTER TABLE characters ADD COLUMN hell_time    INT NOT NULL DEFAULT 0; -- 剩餘的地獄刑期（秒）

-- +goose Down
ALTER TABLE characters DROP COLUMN hell_time;
ALTER TABLE characters DROP COLUMN town_pay;
ALTER TABLE characters DROP COLUMN contribution;
ALTER TABLE characters DROP COLUMN home_town_id;
DROP TABLE towns;
