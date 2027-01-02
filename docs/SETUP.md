# L1JGO-Whale 伺服器架設指南

完整的從零開始架設教學。

---

## 目錄

1. [環境需求](#環境需求)
2. [安裝 PostgreSQL](#安裝-postgresql)
3. [建立資料庫](#建立資料庫)
4. [設定伺服器](#設定伺服器)
5. [準備地圖檔案](#準備地圖檔案)
6. [編譯與啟動](#編譯與啟動)
7. [客戶端連線設定](#客戶端連線設定)
8. [設定 GM 帳號](#設定-gm-帳號)
9. [設定檔完整說明](#設定檔完整說明)
10. [常見問題](#常見問題)

---

## 環境需求

| 軟體 | 最低版本 | 說明 |
|------|----------|------|
| Go | 1.23+ | [下載頁面](https://go.dev/dl/) |
| PostgreSQL | 14+ | [下載頁面](https://www.postgresql.org/download/) |
| 天堂 3.80C 客戶端 | 台版 3.80C | 需自行準備 |

### 作業系統

支援 Windows、Linux、macOS。本文以 Windows 為主要範例。

---

## 安裝 PostgreSQL

### Windows

1. 從 [PostgreSQL 官網](https://www.postgresql.org/download/windows/) 下載安裝程式
2. 安裝時記住你設定的超級使用者密碼（預設使用者名稱為 `postgres`）
3. 預設埠號為 `5432`，保持不變即可
4. 安裝完成後，確認 PostgreSQL 服務已啟動

### Linux (Ubuntu/Debian)

```bash
sudo apt update
sudo apt install postgresql postgresql-contrib
sudo systemctl start postgresql
sudo systemctl enable postgresql
```

---

## 建立資料庫

### 方法一：使用 psql 命令列

```bash
# Windows：開啟 "SQL Shell (psql)" 或命令提示字元
psql -U postgres

# 輸入密碼後，執行：
CREATE DATABASE l1jgo;
\q
```

### 方法二：使用 pgAdmin

1. 開啟 pgAdmin（隨 PostgreSQL 一同安裝）
2. 連線到本機 PostgreSQL 伺服器
3. 右鍵 Databases → Create → Database
4. 名稱輸入 `l1jgo`，按 Save

> **注意**：資料庫表格會在伺服器首次啟動時自動建立（透過 goose 遷移工具），不需要手動建表。

---

## 設定伺服器

編輯 `server/config/server.toml`：

### 必須修改的設定

```toml
[database]
# 將 postgres 和密碼改為你的 PostgreSQL 設定
dsn = "postgres://postgres:你的密碼@localhost:5432/l1jgo?sslmode=disable"
```

### 建議修改的設定

```toml
[network]
bind_address = "0.0.0.0:7001"  # 監聽埠號，需與客戶端一致

[rates]
exp_rate = 1      # 經驗值倍率（1=正常, 10=十倍, 5000=五千倍）
drop_rate = 1     # 掉寶倍率
gold_rate = 1     # 金幣倍率

[character]
auto_create_accounts = true  # true=輸入新帳號自動註冊, false=需手動建帳
```

---

## 準備地圖檔案

伺服器需要從客戶端 `.s32` 地圖檔解析後的碰撞資料（`.txt` 格式），用於碰撞偵測和移動驗證。

1. 使用地圖解析工具將客戶端的 `.s32` 檔轉換為 `.txt` 格式
2. 將轉換後的檔案放到專案根目錄的 `map/` 資料夾
3. 檔案命名格式：`<mapID>.txt`（例如 `2005.txt`）

> **注意**：`.s32` 是客戶端原始的地圖二進制格式，伺服器不直接使用。沒有對應地圖資料的地圖，NPC 移動和碰撞偵測將無法正常運作，但玩家仍可登入。

---

## 編譯與啟動

### 方法一：使用 Makefile

```bash
cd server
make run
```

### 方法二：手動編譯

```bash
cd server
go build -o l1jgo ./cmd/l1jgo
./l1jgo              # Linux/macOS
.\l1jgo.exe          # Windows
```

### 方法三：直接執行（開發用）

```bash
cd server
go run ./cmd/l1jgo
```

### 啟動成功畫面

```
  ┌───────────────────────────────────────────┐
  │           L1JGO-Whale  v0.3.6             │
  │      天堂 3.80C · Go 遊戲伺服器           │
  └───────────────────────────────────────────┘

  伺服器: L1JGO-Whale (編號: 1)

  ── 資料庫 ───────────────────────────────────
  ✓ PostgreSQL 連線成功
  ✓ 資料庫遷移完成

  ── 資料載入 ─────────────────────────────────
  NPC 模板 ····························· 3428
  地圖資料 ······························ 599
  NPC 生成 ···························· 29407
  NPC 動作 ····························· 1111
  道具模板 ····························· 2992
  商店 ·································· 129
  掉寶表 ······························· 1015
  傳送點 ······························· 1135
  傳送選單 ······························ 199
  傳送門 ······························· 1641
  技能 ·································· 253
  怪物技能 ······························ 588
  ✓ 遊戲規則載入完成

  ── 伺服器就緒 ───────────────────────────────
  ▶ 監聽位址 0.0.0.0:7001
  ▶ 遊戲迴圈啟動 (tick: 200ms)
```

看到 `伺服器就緒` 即表示啟動成功。

---

## 客戶端連線設定

將天堂 3.80C 客戶端的伺服器連線位址設定為：

- **IP**：`127.0.0.1`（本機）或你的伺服器 IP
- **Port**：`7001`（與 `server.toml` 的 `bind_address` 一致）

---

## 設定 GM 帳號

首次登入後，使用 psql 或 pgAdmin 修改帳號權限：

```sql
-- 將帳號設為 GM（access_level = 200）
UPDATE accounts SET access_level = 200 WHERE name = '你的帳號名';
```

| access_level | 權限 |
|-------------|------|
| 0 | 一般玩家 |
| 200 | GM（可使用 GM 指令） |

設定完成後重新登入即可使用 GM 指令（以 `.` 開頭，例如 `.level 52`）。

---

## 設定檔完整說明

以下是 `server/config/server.toml` 各設定項的詳細說明：

### [server] 伺服器基本設定

| 設定 | 預設值 | 說明 |
|------|--------|------|
| `name` | `"L1JGO-Whale"` | 伺服器名稱 |
| `id` | `1` | 伺服器編號 |
| `language` | `3` | 語系：0=美國, 3=台灣, 4=日本, 5=中國 |

### [database] 資料庫設定

| 設定 | 預設值 | 說明 |
|------|--------|------|
| `dsn` | - | PostgreSQL 連線字串 |
| `max_open_conns` | `20` | 最大連線數 |
| `max_idle_conns` | `5` | 閒置連線數 |
| `conn_max_lifetime` | `"30m"` | 連線最大存活時間 |

### [network] 網路設定

| 設定 | 預設值 | 說明 |
|------|--------|------|
| `bind_address` | `"0.0.0.0:7001"` | 監聽位址與埠號 |
| `tick_rate` | `"200ms"` | 遊戲迴圈間隔（每秒 5 tick） |
| `in_queue_size` | `128` | 每連線輸入佇列大小 |
| `out_queue_size` | `2048` | 每連線輸出佇列大小 |
| `max_packets_per_tick` | `32` | 每 tick 每連線最大封包數 |
| `write_timeout` | `"10s"` | 寫入逾時 |
| `login_timeout` | `"5m"` | 連線後必須登入的期限，逾時斷線；`"0s"` 代表不限制 |
| `idle_timeout` | `"0s"` | 多久沒有操作就斷線，例如 `"15m"`；`"0s"` 代表不檢查。擺攤中的玩家除外；掛著釣魚或停在選角畫面也算沒有操作 |
| `max_connections` | `2000` | 同時連線總數上限；`0` 代表不限制 |
| `max_connections_per_ip` | `20` | 單一 IP 的同時連線上限；`0` 代表不限制。網咖或共用外網 IP 請調高；Docker 版設定檔為 `0` |

### [rates] 倍率設定

| 設定 | 預設值 | 說明 |
|------|--------|------|
| `exp_rate` | `1` | 經驗值倍率 |
| `drop_rate` | `1` | 掉寶倍率 |
| `gold_rate` | `1` | 金幣倍率 |
| `lawful_rate` | `1.0` | 正義值倍率 |

### [world] 天氣與地上的道具

| 設定 | 預設值 | 說明 |
|------|--------|------|
| `weather_enabled` | `true` | 自動變換天氣 |
| `weather_interval_ticks` | `3000` | 多久變一次天氣，每秒 5 tick，`3000` 是 10 分鐘；`0` 代表不自動變天 |
| `ground_item_expiry` | `1500` | 丟在地上的道具多久後消失，`1500` 是 5 分鐘；`0` 代表不會消失。血盟小屋裡的道具一律不消失 |

### [enchant] 衝裝設定

| 設定 | 預設值 | 說明 |
|------|--------|------|
| `weapon_chance` | `0.10` | 武器衝裝係數 C，成功率是 (100+3C)/3 %，+9 以上再除以 2（C 以百分比計，0.10 等於 10） |
| `armor_chance` | `0.10` | 防具衝裝係數 C，成功率是 (100+等級×C)/等級 %，+9 以上再除以 2 |

### [character] 角色設定

| 設定 | 預設值 | 說明 |
|------|--------|------|
| `default_slots` | `6` | 預設角色欄位數 |
| `auto_create_accounts` | `true` | 自動建立帳號 |
| `delete_7_days` | `true` | 啟用 7 天刪除等待期 |
| `delete_7_days_min_level` | `5` | 等待刪除的最低等級 |
| `client_language_code` | `"MS950"` | 客戶端文字編碼 |

### [gameplay] 聊天等級限制

| 設定 | 預設值 | 說明 |
|------|--------|------|
| `world_chat_min_level` | `30` | 世界與交易頻道的最低等級；`0` 代表不限制 |
| `whisper_min_level` | `5` | 密語的最低等級；`0` 代表不限制 |

GM 不受限制。

### [gameplay] 倉庫上限

| 設定 | 預設值 | 說明 |
|------|--------|------|
| `warehouse_personal_limit` | `150` | 個人、精靈與角色專屬倉庫最多放幾種道具；`0` 代表不限制 |
| `warehouse_clan_limit` | `200` | 血盟倉庫最多放幾種道具；`0` 代表不限制 |

`[gameplay]` 的其他設定請看 `config/server.toml` 裡的說明。

### [announcement] 公告

| 設定 | 預設值 | 說明 |
|------|--------|------|
| `login` | `[]` | 登入時依序顯示的公告，例如 `["歡迎來到伺服器", "週三早上例行維護"]` |
| `cycle` | `[]` | 全服輪流播放的公告，每次播一則 |
| `cycle_minutes` | `10` | 播放間隔（分鐘）；`0` 代表不播放 |

### [logging] 日誌設定

| 設定 | 預設值 | 說明 |
|------|--------|------|
| `level` | `"info"` | 日誌等級：debug, info, warn, error |
| `format` | `"console"` | 輸出格式：console 或 json |
| `file_dir` | `"logs"` | 日誌檔目錄，每天一個 `l1jgo-日期.log`；遊戲邏輯異常時會替所有玩家存檔後停止，錯誤寫在當天的日誌；其他當掉的錯誤寫在 `crash.log`。空字串代表不存檔（Docker 版預設） |
| `file_level` | `"info"` | 寫入檔案的最低等級 |
| `file_retention_days` | `30` | 日誌檔保留天數，過期自動刪除；`0` 代表永久保留 |

### [backup] 資料庫備份

| 設定 | 預設值 | 說明 |
|------|--------|------|
| `enabled` | `true` | 自動備份資料庫，不需要另外安裝 PostgreSQL 工具 |
| `dir` | `"backups"` | 備份目錄，檔名為 `l1jgo-日期-時間.zip`；檔案含帳號資料，不要公開 |
| `interval` | `"24h"` | 備份間隔；啟動時若距離上次備份已超過間隔，會立刻備份 |
| `keep_days` | `14` | 保留天數，過期自動刪除；`0` 代表永久保留，最新一份一定保留 |

### [item_flow] 道具流向紀錄

| 設定 | 預設值 | 說明 |
|------|--------|------|
| `enabled` | `true` | 記錄玩家背包每次增減的時間、數量、原因、對象與地點 |
| `retention_days` | `90` | 保留天數，過期自動刪除；`0` 代表永久保留。紀錄按天（UTC，台灣時間早上 8 點換日）分開存，整天都過期才會一次刪掉 |

在管理網頁的角色頁按「道具流向」查詢；設定管理密碼後可以直接補回減少的道具。也可以直接查 `item_flow` 資料表：

```sql
SELECT created_at, item_name, delta, count_after, reason, other
FROM item_flow WHERE char_name = '角色名稱' ORDER BY created_at DESC, id DESC LIMIT 100;
```

箭、藥水、金幣等可堆疊道具，相同原因與對象每分鐘合併成一筆。紀錄分批寫入，伺服器當機時最多遺失最後約一分鐘。

天天發生又查不出問題的變動不記錄：打怪撿到的金幣，以及箭、食物、燈、一般藥水、傳送卷軸的掉落、使用、買賣與刪除。金幣漏掉的部分從下一筆的剩餘數量看得出來。

### [chat_log] 聊天紀錄

| 設定 | 預設值 | 說明 |
|------|--------|------|
| `enabled` | `false` | 把玩家的發言寫進資料庫 |
| `whispers` | `false` | 是否連密語一起記錄；`enabled` 為 `true` 時才有作用 |
| `retention_days` | `30` | 保留天數，過期自動刪除；`0` 代表永久保留 |

只記錄真的送出去的發言，不含 GM 指令。用資料庫工具查詢 `chat_log` 資料表：

```sql
SELECT created_at, char_name, channel, target_name, text
FROM chat_log WHERE char_name = '角色名稱' ORDER BY created_at DESC LIMIT 100;
```

`channel`：0 一般、1 密語、2 大喊、3 世界、4 血盟、11 隊伍、12 交易、13 幹部、15 聯盟、17 盟主公告。紀錄約每 5 秒寫入一次，伺服器當機時最多遺失最後幾秒。

洗頻自動禁言（2 秒內說到第 4 句，禁言 2 分鐘）不需要設定，GM 不受限制。

### [rate_limit] 流量限制

| 設定 | 預設值 | 說明 |
|------|--------|------|
| `enabled` | `true` | 啟用流量限制 |
| `login_attempts_per_minute` | `10` | 同一 IP 每分鐘可登入失敗的次數（自動建立帳號也計入），超過就斷線；`0` 代表不限制。Docker 版設定檔為 `60` |
| `packets_per_second` | `60` | 每秒最大封包數 |
| `attack_tolerance` | `125` | 攻擊頻率上限：理論攻速的百分比，超過的攻擊不算；`0` = 不檢查。GM 不受限制；移動太快只寫日誌，不阻擋 |

---

## 常見問題

### Q: 啟動時出現 `database: connect to db` 錯誤

**A**: 檢查 PostgreSQL 是否正在執行，以及 `server.toml` 中的 `dsn` 設定是否正確（帳號、密碼、埠號、資料庫名稱）。

### Q: 客戶端無法連線

**A**: 確認：
1. 伺服器已顯示 `▶ 監聽位址` 訊息
2. 客戶端的 IP 和埠號與 `bind_address` 一致
3. 防火牆沒有封鎖該埠號

### Q: 如何關閉伺服器？

**A**: 在遊戲內用 GM 指令 `.shutdown 5` 倒數 5 分鐘，期間會自動公告，時間到存檔並關閉；`.shutdown cancel` 可取消。Ctrl+C 與 `docker stop` 會立即存檔並關閉，不倒數。

Docker 版設定為自動重啟，`.shutdown` 結束後伺服器會重新啟動；要真的停下來請用 `docker compose stop`。

### Q: 如何修改倍率？

**A**: 編輯 `server/config/server.toml` 中的 `[rates]` 區塊，修改後需重啟伺服器。

### Q: 資料庫表格需要手動建嗎？

**A**: 不需要。伺服器首次啟動時會自動執行資料庫遷移（goose），自動建立所有需要的表格。

### Q: 如何備份資料？

**A**: 伺服器執行時每天自動備份到 `backups/`，保留 14 天（見 `[backup]` 設定）。要立刻備份一份：
```bash
l1jgo backup
```

還原前先關閉遊戲伺服器與管理網頁，再執行：
```bash
l1jgo restore backups/l1jgo-20261223-120000.zip
```

Docker 版：
```bash
docker compose stop l1jgo
docker compose run --rm l1jgo ./l1jgo restore backups/l1jgo-20261223-120000.zip
docker compose start l1jgo
```

- 指令讀取的設定檔和伺服器相同，用環境變數 `L1JGO_CONFIG` 指定。
- 還原會先建立新的資料庫，成功後才換上；原本的資料庫改名為 `l1jgo_before_日期_時間` 保留，確認沒問題後再自行刪除。中途失敗時原本的資料庫不變。
- 資料庫帳號需要建立資料庫的權限（`CREATEDB`）。
- 舊版伺服器的備份可以還原到新版，會自動升級；新版的備份不能還原到舊版。
- 備份的是最近一次存檔的內容，線上玩家最後幾分鐘的進度可能不在裡面。
- 血盟紋章存在 `emblem/` 目錄，不在備份裡，搬家時要一起複製。
- `backups/` 和資料庫在同一顆硬碟時，硬碟故障會一起遺失，建議定期複製到別的地方。

### Q: 如何查看詳細日誌？

**A**: 過去的日誌在 `logs/` 目錄，每天一個檔案。要看更詳細的內容，修改 `server.toml` 中的日誌等級：
```toml
[logging]
level = "debug"       # 視窗顯示所有封包收發等詳細資訊
file_level = "debug"  # 檔案也記錄詳細資訊（檔案會變很大）
```

### Q: 玩家一打怪客戶端就閃退？

**A**: 浮動傷害數字用的特效需要擴充的變身檔，玩家的客戶端沒載入時收到就會閃退。先確認登入器有套用變身檔；無法讓所有玩家都載入時，關閉傷害數字：
```toml
[gameplay]
damage_numbers = false
```
