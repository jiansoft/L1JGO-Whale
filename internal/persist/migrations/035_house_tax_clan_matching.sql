-- +goose Up
-- 035: 血盟小屋開始收稅、血盟推薦寫入資料庫

-- 之前沒有地方可以繳稅，期限早已過期的小屋不能一啟用就收回，統一從現在起給 10 天。
UPDATE houses SET tax_deadline = NOW() + INTERVAL '10 days'
WHERE tax_deadline < NOW() + INTERVAL '10 days';

-- 每個角色對同一個血盟只能有一筆申請
DELETE FROM clan_matching_apclist a USING clan_matching_apclist b
WHERE a.id > b.id AND a.clan_id = b.clan_id AND a.pc_objid = b.pc_objid;
CREATE UNIQUE INDEX IF NOT EXISTS uq_clan_matching_apc ON clan_matching_apclist(clan_id, pc_objid);

-- +goose Down
DROP INDEX IF EXISTS uq_clan_matching_apc;
