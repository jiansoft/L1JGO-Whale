-- +goose Up

-- 擺在血盟小屋裡的家具，伺服器重啟後用來擺回原位。
-- item_obj_id 是對應的道具（character_items.obj_id），一件道具只能擺一次。
CREATE TABLE IF NOT EXISTS furniture (
    item_obj_id INTEGER PRIMARY KEY,
    npc_id      INTEGER NOT NULL,
    x           INTEGER NOT NULL,
    y           INTEGER NOT NULL,
    map_id      SMALLINT NOT NULL
);

-- +goose Down

DROP TABLE IF EXISTS furniture;
