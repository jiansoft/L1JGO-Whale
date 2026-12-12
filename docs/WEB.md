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

先在有遊戲客戶端的機器匯出一次：

```powershell
go run ./cmd/l1jgo-web -export-icons -client-dir "D:\你的\天堂客戶端目錄"
```

圖示會寫到 `data/icons/<編號>.png`（道具與法術圖示），並附上法術對照表 `spellicon.idx`。
Buff 的圖示依法術表；表裡沒有的（騎士、龍騎士、幻術師技能與藥水狀態）用同名技能書或道具的圖示。把這個資料夾複製到 prod 的遊戲目錄即可，prod 不需要客戶端；放別處時用 `-icons-dir` / `L1JGO_ICONS_DIR` 指定。
沒有圖示目錄時，若有指定 `-client-dir` 會直接讀客戶端。

`data/icons/` 是遊戲素材，已列入 `.gitignore`，請勿提交到版控。

## 部署到 prod

不需要客戶端，也不需要原始碼。先編譯（prod 是 Linux 時先設 `$env:GOOS="linux"; $env:GOARCH="amd64"`）：

```powershell
go build -o l1jgo-web.exe ./cmd/l1jgo-web
```

prod 的遊戲目錄需要有：

- 編譯出的 `l1jgo-web` 執行檔（樣板與 JavaScript 已內嵌）
- `config/server.toml`（讀資料庫連線）
- `data/yaml/`、`scripts/core/tables.lua`（名稱與經驗表）
- `data/icons/`（匯出的圖示）

在遊戲目錄直接執行即可。預設只能從本機瀏覽；要讓別台電腦連線需設 `L1JGO_WEB_PASSWORD` 並加 `-addr 0.0.0.0:8080`。

## 安全

頁面含全部帳號與角色資料。監聽非本機位址時一定要設 `L1JGO_WEB_PASSWORD`，
且 Basic Auth 未加密，對外請放在 HTTPS 反向代理或 VPN 後面。
資料庫連線強制 `default_transaction_read_only`；建議另外建立只有 `SELECT` 權限的帳號給本工具使用。
