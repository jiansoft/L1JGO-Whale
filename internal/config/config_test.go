package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.toml")
	if err := os.WriteFile(path, []byte("[server]\nname = \"測試\"\n[rates]\nexp_rate = 3.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	// 有寫的覆蓋預設，沒寫的保留預設
	if cfg.Server.Name != "測試" || cfg.Rates.ExpRate != 3 || cfg.Rates.DropRate != 1 || cfg.Gameplay.NoviceMaxLevel != 20 || cfg.Server.StartTime == 0 {
		t.Fatalf("cfg=%+v", cfg)
	}
	if _, err := Load(path + ".none"); err == nil {
		t.Fatal("缺檔應回報錯誤")
	}
	if err := os.WriteFile(path, []byte("[server"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("格式錯誤應回報錯誤")
	}
}

func TestLoadRepoConfig(t *testing.T) {
	cfg, err := Load("../../config/server.toml")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Network.MaxConnections != 2000 || cfg.Network.MaxConnectionsPerIP != 20 || cfg.RateLimit.LoginAttemptsPerMinute != 10 {
		t.Fatalf("連線與登入上限 %+v %+v", cfg.Network, cfg.RateLimit)
	}
	if cfg.Gameplay.WarTime != 2*time.Hour || cfg.Gameplay.WarInterval != 96*time.Hour {
		t.Fatalf("攻城時間設定 %v / %v", cfg.Gameplay.WarTime, cfg.Gameplay.WarInterval)
	}
}
