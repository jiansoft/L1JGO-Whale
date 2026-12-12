# Web 狀態網頁（l1jgo-web）

唯讀狀態網頁，與遊戲伺服器分開的獨立執行檔（`cmd/l1jgo-web`，實作在 `internal/webui`）。

- **系統狀態**：遊戲埠是否可連、帳號／角色／血盟／寵物數量、金幣總量、資料庫大小、職業與等級分布。
- **角色**：狀態、能力值（基礎／裝備／Buff）、裝備中道具、背包、倉庫、Buff、技能、任務、寵物。
- **血盟**：盟主、人數、城堡與小屋。

## 執行

需要 Go 1.27 以上與遊戲用的 PostgreSQL。在 repo 根目錄執行，Windows 也可用 `start-web.cmd`：

```powershell
go run ./cmd/l1jgo-web -client-dir "D:\你的\天堂客戶端目錄"
```

開啟 <http://127.0.0.1:8080>。

| 參數 / 環境變數 | 預設值 | 說明 |
|---|---|---|
| `-addr` / `L1JGO_WEB_ADDR` | `127.0.0.1:8080` | 監聽位址 |
| `-game-dir` / `L1JGO_GAME_DIR` | `.`（目前目錄） | 遊戲伺服器目錄 |
| `-client-dir` / `L1JGO_CLIENT_DIR` | （無） | 遊戲客戶端目錄；設定後顯示道具圖示 |
| `L1JGO_WEB_DSN` | 讀遊戲設定檔 | 覆寫資料庫連線字串 |
| `L1JGO_WEB_PASSWORD` | （無） | 設定後需 Basic Auth（帳號任意） |

遊戲設定檔的選擇順序：`L1JGO_CONFIG` → `config/server.local.toml` → `config/server.toml`。

## 資料的限制

- 只讀資料庫，看到的是**最後一次存檔**的內容（自動存檔約 5 分鐘一次，離線時也會存）。
- 在線狀態是**帳號層級**；伺服器異常結束後旗標可能殘留。
- 資料庫只存基礎能力值。裝備加成由本工具依 YAML 推算，不含套裝、特殊衝裝效果、魔法娃娃等。
- 道具、技能、地圖等名稱在啟動時載入，改了遊戲資料檔需重啟。

## 道具圖示

執行時從客戶端的 `Sprite*.idx` / `.pak` 讀取 `<inv_gfx>.tbt` 轉成 PNG，不會把圖檔寫入本專案。遊戲素材有版權，請勿提交到版控。

## 安全

頁面含全部帳號與角色資料。監聽非本機位址時一定要設 `L1JGO_WEB_PASSWORD`，
且 Basic Auth 未加密，對外請放在 HTTPS 反向代理或 VPN 後面。
資料庫連線強制 `default_transaction_read_only`；建議另外建立只有 `SELECT` 權限的帳號給本工具使用。
