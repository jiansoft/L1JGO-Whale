package webui

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

type config struct {
	Addr        string
	GameDir     string
	DSN         string
	ClientDir   string // 遊戲客戶端目錄（道具圖示來源，選填）
	GameAddr    string
	IconsDir    string // 匯出的圖示目錄
	ExportIcons bool   // 匯出圖示後結束
	Password    string // 只從環境變數讀，避免出現在 process 參數列
	// AdminPassword 啟用「新增道具到倉庫」；未設定時網頁完全唯讀。
	AdminPassword string
}

type gameConfig struct {
	Server struct {
		Name string `toml:"name"`
	} `toml:"server"`
	Database struct {
		DSN string `toml:"dsn"`
	} `toml:"database"`
	Network struct {
		BindAddress string `toml:"bind_address"`
	} `toml:"network"`
}

func loadConfig(args []string) (config, string, error) {
	fs := flag.NewFlagSet("l1jgo-web", flag.ContinueOnError)
	var cfg config
	fs.StringVar(&cfg.Addr, "addr", cmp.Or(os.Getenv("L1JGO_WEB_ADDR"), "127.0.0.1:8080"), "Web UI 監聽位址")
	fs.StringVar(&cfg.GameDir, "game-dir", cmp.Or(os.Getenv("L1JGO_GAME_DIR"), "."), "遊戲伺服器目錄（預設目前目錄）")
	fs.StringVar(&cfg.ClientDir, "client-dir", os.Getenv("L1JGO_CLIENT_DIR"), "遊戲客戶端目錄（顯示道具圖示用）")
	fs.StringVar(&cfg.IconsDir, "icons-dir", os.Getenv("L1JGO_ICONS_DIR"), "圖示 PNG 目錄（預設 <game-dir>/data/icons）")
	fs.BoolVar(&cfg.ExportIcons, "export-icons", false, "從 -client-dir 匯出所有道具圖示到 -icons-dir 後結束")
	if err := fs.Parse(args); err != nil {
		return cfg, "", err
	}
	cfg.Password = os.Getenv("L1JGO_WEB_PASSWORD")
	cfg.AdminPassword = os.Getenv("L1JGO_WEB_ADMIN_PASSWORD")
	if cfg.IconsDir == "" {
		cfg.IconsDir = filepath.Join(cfg.GameDir, "data", "icons")
	}

	var gc gameConfig
	path := gameConfigPath(cfg.GameDir, os.Getenv("L1JGO_CONFIG"))
	if _, err := toml.DecodeFile(path, &gc); err != nil {
		return cfg, "", fmt.Errorf("讀取 %s（請用 -game-dir 指定遊戲目錄）: %w", path, err)
	}

	cfg.DSN = cmp.Or(os.Getenv("L1JGO_WEB_DSN"), gc.Database.DSN)
	if cfg.DSN == "" {
		return cfg, "", errors.New("找不到資料庫 DSN（server.toml 或 L1JGO_WEB_DSN）")
	}

	if host, port, err := net.SplitHostPort(gc.Network.BindAddress); err == nil {
		if host == "" || host == "0.0.0.0" || host == "::" {
			host = "127.0.0.1"
		}
		cfg.GameAddr = net.JoinHostPort(host, port)
	}

	// 對外開放時一定要有密碼：頁面含全部帳號與角色資料
	if !isLoopback(cfg.Addr) && cfg.Password == "" {
		return cfg, "", errors.New("監聽非本機位址時必須設定 L1JGO_WEB_PASSWORD")
	}
	return cfg, gc.Server.Name, nil
}

// gameConfigPath 與遊戲伺服器用同一套規則：L1JGO_CONFIG 優先；
// 否則有本機啟動用的 server.local.toml（start-local.cmd）就用它，最後才是 server.toml。
func gameConfigPath(gameDir, override string) string {
	if override != "" {
		return override
	}
	local := filepath.Join(gameDir, "config", "server.local.toml")
	if _, err := os.Stat(local); err == nil {
		return local
	}
	return filepath.Join(gameDir, "config", "server.toml")
}

func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
