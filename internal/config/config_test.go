package config

import (
	"os"
	"path/filepath"
	"slices"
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
	if len(cfg.UnknownKeys) != 0 || !cfg.Gameplay.DamageNumbers || cfg.Logging.FileDir != "logs" || cfg.Logging.FileLevel != "info" || cfg.Logging.FileRetentionDays != 30 {
		t.Fatalf("未知名稱 %v，日誌 %+v", cfg.UnknownKeys, cfg.Logging)
	}
	if cfg.Gameplay.WorldChatMinLevel != 30 || cfg.Gameplay.WhisperMinLevel != 5 || cfg.Announcement.CycleMinutes != 10 || len(cfg.Announcement.Login)+len(cfg.Announcement.Cycle) != 0 {
		t.Fatalf("聊天等級與公告的預設值 %+v %+v", cfg.Gameplay, cfg.Announcement)
	}
	if cfg.Network.IdleTimeout != 0 || cfg.ChatLog != (ChatLogConfig{RetentionDays: 30}) {
		t.Fatalf("閒置斷線與聊天紀錄預設關閉 %v %+v", cfg.Network.IdleTimeout, cfg.ChatLog)
	}
	if err := os.WriteFile(path, []byte("[announcement]\nlogin = [\"歡迎\"]\ncycle = [\"一\", \"二\"]\ncycle_minutes = 3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg, err = Load(path); err != nil || !slices.Equal(cfg.Announcement.Login, []string{"歡迎"}) || len(cfg.Announcement.Cycle) != 2 || cfg.Announcement.CycleMinutes != 3 {
		t.Fatalf("公告設定 %+v err=%v", cfg.Announcement, err)
	}
	if err := os.WriteFile(path, []byte("[network]\nread_timeout = \"1s\"\n[lua]\npath = \"x\"\n[lua.sub]\na = 1\n[rates]\nexp_rate = 2.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil || cfg.Rates.ExpRate != 2 || !slices.Equal(cfg.UnknownKeys, []string{"network.read_timeout", "lua"}) {
		t.Fatalf("未知名稱 %v err=%v", cfg.UnknownKeys, err)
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
	if cfg.Network.MaxConnections != 2000 || cfg.Network.MaxConnectionsPerIP != 20 || cfg.RateLimit.LoginAttemptsPerMinute != 10 || cfg.RateLimit.AttackTolerance != 125 || defaults().RateLimit.AttackTolerance != 125 {
		t.Fatalf("連線與登入上限 %+v %+v", cfg.Network, cfg.RateLimit)
	}
	if !cfg.Gameplay.DamageNumbers || cfg.Logging.FileDir != "logs" {
		t.Fatalf("傷害數字與日誌檔 %v %+v", cfg.Gameplay.DamageNumbers, cfg.Logging)
	}
	if want := (BackupConfig{Enabled: true, Dir: "backups", Interval: 24 * time.Hour, KeepDays: 14}); cfg.Backup != want || defaults().Backup != want {
		t.Fatalf("備份設定 %+v", cfg.Backup)
	}
	if cfg.Network.IdleTimeout != 0 || cfg.ChatLog != defaults().ChatLog {
		t.Fatalf("閒置斷線與聊天紀錄 %v %+v", cfg.Network.IdleTimeout, cfg.ChatLog)
	}
	docker, err := Load("../../config/server.docker.toml")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.UnknownKeys)+len(docker.UnknownKeys) != 0 {
		t.Fatalf("附帶的設定檔有不認得的名稱：%v %v", cfg.UnknownKeys, docker.UnknownKeys)
	}
	if want := (WorldConfig{WeatherEnabled: true, WeatherInterval: 3000, GroundItemExpiry: 1500}); cfg.World != want || docker.World != want || defaults().World != want {
		t.Fatalf("天氣與地上道具 %+v %+v", cfg.World, docker.World)
	}
	if cfg.Gameplay.WarTime != 2*time.Hour || cfg.Gameplay.WarInterval != 96*time.Hour {
		t.Fatalf("攻城時間設定 %v / %v", cfg.Gameplay.WarTime, cfg.Gameplay.WarInterval)
	}
}
