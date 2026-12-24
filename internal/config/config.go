package config

import (
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Server       ServerConfig       `toml:"server"`
	Database     DatabaseConfig     `toml:"database"`
	Persistence  PersistenceConfig  `toml:"persistence"`
	Network      NetworkConfig      `toml:"network"`
	Rates        RatesConfig        `toml:"rates"`
	Enchant      EnchantConfig      `toml:"enchant"`
	World        WorldConfig        `toml:"world"`
	Character    CharacterConfig    `toml:"character"`
	Gameplay     GameplayConfig     `toml:"gameplay"`
	AntiCheat    AntiCheatConfig    `toml:"anti_cheat"`
	Debug        DebugConfig        `toml:"debug"`
	Logging      LoggingConfig      `toml:"logging"`
	RateLimit    RateLimitConfig    `toml:"rate_limit"`
	ItemFlow     ItemFlowConfig     `toml:"item_flow"`
	ChatLog      ChatLogConfig      `toml:"chat_log"`
	Backup       BackupConfig       `toml:"backup"`
	Announcement AnnouncementConfig `toml:"announcement"`

	// UnknownKeys 是設定檔裡伺服器不認得的名稱（拼錯或已改名），這些設定不會生效。
	UnknownKeys []string `toml:"-"`
}

// BackupConfig 是資料庫自動備份的設定。
type BackupConfig struct {
	Enabled  bool          `toml:"enabled"`
	Dir      string        `toml:"dir"`
	Interval time.Duration `toml:"interval"`
	KeepDays int           `toml:"keep_days"` // 保留天數，0 = 永久保留
}

// ItemFlowConfig 是道具流向紀錄的設定。
type ItemFlowConfig struct {
	Enabled       bool `toml:"enabled"`
	RetentionDays int  `toml:"retention_days"` // 保留天數，0 = 永久保留
}

// ChatLogConfig 是聊天紀錄的設定。
type ChatLogConfig struct {
	Enabled       bool `toml:"enabled"`
	Whispers      bool `toml:"whispers"`       // 是否連密語一起記錄
	RetentionDays int  `toml:"retention_days"` // 保留天數，0 = 永久保留
}

type PersistenceConfig struct {
	BatchIntervalTicks int    `toml:"batch_interval_ticks"` // auto-save every N ticks (default 1500 = 5 min)
	WALSyncMode        string `toml:"wal_sync_mode"`        // "sync" or "async" (default "sync")
}

type WorldConfig struct {
	WeatherEnabled   bool `toml:"weather_enabled"`
	WeatherInterval  int  `toml:"weather_interval_ticks"` // ticks between weather changes
	GroundItemExpiry int  `toml:"ground_item_expiry"`     // ticks before ground items expire
}

type AntiCheatConfig struct {
	SpeedThreshold     float64 `toml:"speed_threshold"`      // max tiles/second before flagging
	TeleportValidation bool    `toml:"teleport_validation"`  // validate teleport destinations
	DuplicateItemCheck bool    `toml:"duplicate_item_check"` // detect duplicated item IDs
}

type EnchantConfig struct {
	WeaponChance float64 `toml:"weapon_chance"` // success rate above safe enchant (0.0-1.0)
	ArmorChance  float64 `toml:"armor_chance"`  // success rate above safe enchant (0.0-1.0)
	AttrChance   float64 `toml:"attr_chance"`   // 武器屬性強化卷軸成功率（Java AttrEnchantChance，0.0-1.0）
}

type ServerConfig struct {
	Name      string `toml:"name"`
	ID        int    `toml:"id"`
	Language  int    `toml:"language"` // 0=US, 3=Taiwan, 4=Japan, 5=China
	StartTime int64  // set at boot, not from config
}

type DatabaseConfig struct {
	DSN             string        `toml:"dsn"`
	MaxOpenConns    int           `toml:"max_open_conns"`
	MaxIdleConns    int           `toml:"max_idle_conns"`
	ConnMaxLifetime time.Duration `toml:"conn_max_lifetime"`
}

type NetworkConfig struct {
	BindAddress       string        `toml:"bind_address"`
	TickRate          time.Duration `toml:"tick_rate"`
	InQueueSize       int           `toml:"in_queue_size"`
	OutQueueSize      int           `toml:"out_queue_size"`
	MaxPacketsPerTick int           `toml:"max_packets_per_tick"`
	WriteTimeout      time.Duration `toml:"write_timeout"`
	LoginTimeout      time.Duration `toml:"login_timeout"` // 連線後必須登入的期限，0 = 不限制

	IdleTimeout time.Duration `toml:"idle_timeout"` // 多久沒有操作就斷線，0 = 不檢查

	MaxConnections      int `toml:"max_connections"`        // 同時連線總數上限，0 = 不限制
	MaxConnectionsPerIP int `toml:"max_connections_per_ip"` // 單一 IP 的同時連線上限，0 = 不限制
}

type RatesConfig struct {
	ExpRate    float64 `toml:"exp_rate"`
	DropRate   float64 `toml:"drop_rate"`
	GoldRate   float64 `toml:"gold_rate"`
	LawfulRate float64 `toml:"lawful_rate"`
	KarmaRate  float64 `toml:"karma_rate"`
	PetExpRate float64 `toml:"pet_exp_rate"`
}

type CharacterConfig struct {
	DefaultSlots         int    `toml:"default_slots"`
	AutoCreateAccounts   bool   `toml:"auto_create_accounts"`
	Delete7Days          bool   `toml:"delete_7_days"`
	Delete7DaysMinLevel  int    `toml:"delete_7_days_min_level"`
	ClientLanguageCode   string `toml:"client_language_code"`
	ChangeTitleByOneself bool   `toml:"change_title_by_oneself"`
}

// GameplayConfig holds tunable game constants that server admins may want to adjust.
// Previously these were scattered as magic numbers across handler code.
type GameplayConfig struct {
	// DamageNumbers 決定打怪時是否送出浮動傷害數字。數字用的特效編號（12266～12316）
	// 需要擴充的變身檔，沒載入變身檔的客戶端收到會閃退。
	DamageNumbers bool `toml:"damage_numbers"`

	// Board (bulletin board)
	BoardPostCost int `toml:"board_post_cost"` // adena cost to write a board post
	BoardPageSize int `toml:"board_page_size"` // posts per page

	// Mail
	MailSendCost  int `toml:"mail_send_cost"`   // adena cost to send mail
	MailMaxPerBox int `toml:"mail_max_per_box"` // max messages per mailbox type

	// 血盟
	ClanAlliance bool `toml:"clan_alliance"` // 允許血盟君主之間聯合血盟（Java Config.CLAN_ALLIANCE，預設開）

	// Warehouse
	WarehousePersonalFee int `toml:"warehouse_personal_fee"` // adena per withdrawal
	WarehouseElfFee      int `toml:"warehouse_elf_fee"`      // mithril count per withdrawal
	// 倉庫最多能放幾種道具，0 代表不限制；個人上限也用在精靈倉庫與角色專屬倉庫
	WarehousePersonalLimit int `toml:"warehouse_personal_limit"`
	WarehouseClanLimit     int `toml:"warehouse_clan_limit"`

	// Repair
	RepairCostPerDurability int `toml:"repair_cost_per_durability"` // adena per durability point

	// Chat
	WorldChatMinFood  int `toml:"world_chat_min_food"`  // minimum food to world chat
	WorldChatFoodCost int `toml:"world_chat_food_cost"` // food consumed per world chat
	WorldChatMinLevel int `toml:"world_chat_min_level"` // 世界與交易頻道的最低等級（Java GlobalChatLevel）
	WhisperMinLevel   int `toml:"whisper_min_level"`    // 密語的最低等級（Java WhisperChatLevel）

	// PvP
	KillMessageLevel int `toml:"kill_message_level"` // min victim level for kill broadcast (0=disabled, default 90)

	// Exclude (block list)
	MaxExcludeList int `toml:"max_exclude_list"` // max entries in block list

	// Character defaults
	InitialFood    int `toml:"initial_food"`     // food on creation / respawn
	BaseAC         int `toml:"base_ac"`          // base AC for all characters
	MaxFoodSatiety int `toml:"max_food_satiety"` // food cap from eating
	HouseHPRBonus  int `toml:"house_hpr_bonus"`  // 血盟小屋 HP 回復加成
	HouseMPRBonus  int `toml:"house_mpr_bonus"`  // 血盟小屋 MP 回復加成

	// EnableTombEffect 啟用 yiwei 客製墓碑效果。
	// 3.80C 原生客戶端沒有墓碑圖檔，只有安裝額外圖檔時才能開啟。
	EnableTombEffect bool `toml:"enable_tomb_effect"`

	// HouseTaxInterval 血盟小屋每次繳稅延長的天數，過期未繳會被收回拍賣（Java: HouseTaxInterval，0 = 不收稅）。
	HouseTaxInterval int `toml:"house_tax_interval"`

	// ElementalStoneAmount 妖精森林地上同時存在的元素石數量（Java: ElementalStoneAmount，0 = 不生成）。
	ElementalStoneAmount int `toml:"elemental_stone_amount"`

	// WarTime 對應 Java altsettings WarTime：單場攻城戰持續時間（預設 2h）。
	WarTime time.Duration `toml:"war_time"`
	// WarInterval 對應 Java altsettings WarInterval：下一場攻城戰距離上一場的間隔（預設 4d = 96h）。
	WarInterval time.Duration `toml:"war_interval"`

	// 新手保護（Java fights.properties: NoviceProtectionIsActive / NoviceMaxLevel / ProtectionLevelRange）：
	// 等級不超過 NoviceMaxLevel 的角色，被高出 NoviceLevelRange 級以上的玩家打死時不扣經驗、不噴裝。
	NoviceProtection bool `toml:"novice_protection"`
	NoviceMaxLevel   int  `toml:"novice_max_level"`
	NoviceLevelRange int  `toml:"novice_level_range"`

	// LevelDownRange 角色比歷史最高等級低這麼多級時強制斷線、拒絕登入（Java: LevelDownRange，0 = 關閉）。
	LevelDownRange int `toml:"level_down_range"`

	// RevivalPotion 升到 99 級時給一瓶返生藥水（Java: RevivalPotion，預設關閉）。
	RevivalPotion bool `toml:"revival_potion"`
}

type DebugConfig struct {
	ShowNpcID bool `toml:"show_npc_id"` // NPC 名稱旁顯示 NPC ID 和 GFX ID
}

type LoggingConfig struct {
	Level  string `toml:"level"`
	Format string `toml:"format"` // "json" or "console"

	FileDir           string `toml:"file_dir"`            // 日誌檔目錄，空字串 = 不存檔
	FileLevel         string `toml:"file_level"`          // 寫入檔案的最低等級
	FileRetentionDays int    `toml:"file_retention_days"` // 日誌檔保留天數，0 = 永久保留
}

// AnnouncementConfig 是送到玩家聊天視窗的公告。
type AnnouncementConfig struct {
	Login        []string `toml:"login"`         // 登入時依序顯示
	Cycle        []string `toml:"cycle"`         // 全服輪流播放，每次一則
	CycleMinutes int      `toml:"cycle_minutes"` // 播放間隔（分鐘），0 = 不播放
}

type RateLimitConfig struct {
	Enabled                bool `toml:"enabled"`
	LoginAttemptsPerMinute int  `toml:"login_attempts_per_minute"` // 同一 IP 每分鐘可失敗的登入次數，0 = 不限制
	PacketsPerSecond       int  `toml:"packets_per_second"`
	AttackTolerance        int  `toml:"attack_tolerance"` // 攻擊頻率上限：理論攻速的百分比，超過的攻擊不算；0 = 不檢查，低於 100 以 100 計算
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	cfg := defaults()
	meta, err := toml.Decode(string(data), cfg)
	if err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	cfg.UnknownKeys = unknownKeys(meta.Undecoded())
	cfg.Server.StartTime = time.Now().Unix()
	return cfg, nil
}

// unknownKeys 列出不認得的設定名稱；整個區段都不認得時只列區段名稱。
func unknownKeys(keys []toml.Key) []string {
	var out []string
	for _, key := range keys {
		reported := false
		for i := 1; i < len(key) && !reported; i++ {
			reported = slices.Contains(out, key[:i].String())
		}
		if !reported {
			out = append(out, key.String())
		}
	}
	return out
}

func defaults() *Config {
	return &Config{
		Server: ServerConfig{
			Name:     "L1JGO-Whale",
			ID:       1,
			Language: 3, // Taiwan
		},
		Database: DatabaseConfig{
			DSN:             "postgres://l1jgo:l1jgo@localhost:5432/l1jgo?sslmode=disable",
			MaxOpenConns:    20,
			MaxIdleConns:    5,
			ConnMaxLifetime: 30 * time.Minute,
		},
		Network: NetworkConfig{
			BindAddress:       "0.0.0.0:7001",
			TickRate:          200 * time.Millisecond,
			InQueueSize:       128,
			OutQueueSize:      2048,
			MaxPacketsPerTick: 32,
			WriteTimeout:      10 * time.Second,
			LoginTimeout:      5 * time.Minute,

			MaxConnections:      2000,
			MaxConnectionsPerIP: 20,
		},
		Persistence: PersistenceConfig{
			BatchIntervalTicks: 1500,   // 5 minutes at 200ms/tick
			WALSyncMode:        "sync", // synchronous WAL writes
		},
		Rates: RatesConfig{
			ExpRate:    1.0,
			DropRate:   1.0,
			GoldRate:   1.0,
			LawfulRate: 1.0,
			KarmaRate:  1.0,
			PetExpRate: 1.0,
		},
		Enchant: EnchantConfig{
			WeaponChance: 0.10, // Java 公式 (100+3C)/3；Java 程式預設 68 會讓 +8 以下必定成功
			ArmorChance:  0.10, // 與武器同一份 rates 設定（EnchantChanceArmor）
			AttrChance:   0.10, // Java rates.properties AttrEnchantChance = 10
		},
		World: WorldConfig{
			WeatherEnabled:   true,
			WeatherInterval:  100, // ~20 seconds at 200ms/tick
			GroundItemExpiry: 300, // ~60 seconds
		},
		Character: CharacterConfig{
			DefaultSlots:         6,
			AutoCreateAccounts:   true,
			Delete7Days:          true,
			Delete7DaysMinLevel:  5,
			ClientLanguageCode:   "MS950",
			ChangeTitleByOneself: true,
		},
		Gameplay: GameplayConfig{
			DamageNumbers:           true,
			BoardPostCost:           300,
			BoardPageSize:           8,
			MailSendCost:            50,
			MailMaxPerBox:           40,
			ClanAlliance:            true,
			WarehousePersonalFee:    30,
			WarehouseElfFee:         2,
			WarehousePersonalLimit:  150,
			WarehouseClanLimit:      200,
			RepairCostPerDurability: 200,
			WorldChatMinFood:        6,
			WorldChatFoodCost:       5,
			WorldChatMinLevel:       30,
			WhisperMinLevel:         5,
			MaxExcludeList:          16,
			InitialFood:             40,
			BaseAC:                  10,
			MaxFoodSatiety:          225,
			HouseHPRBonus:           10,
			HouseMPRBonus:           10,
			HouseTaxInterval:        10,
			ElementalStoneAmount:    300,
			WarTime:                 2 * time.Hour,      // Java WarTime = 2h
			WarInterval:             4 * 24 * time.Hour, // Java WarInterval = 4d
			NoviceMaxLevel:          20,
			NoviceLevelRange:        10,
		},
		AntiCheat: AntiCheatConfig{
			SpeedThreshold:     15.0, // tiles/second (normal walk ~5, haste ~8)
			TeleportValidation: true,
			DuplicateItemCheck: true,
		},
		Logging: LoggingConfig{
			FileDir:           "logs",
			FileLevel:         "info",
			FileRetentionDays: 30,
			Level:             "info",
			Format:            "console",
		},
		ItemFlow:     ItemFlowConfig{Enabled: true, RetentionDays: 90},
		ChatLog:      ChatLogConfig{RetentionDays: 30},
		Announcement: AnnouncementConfig{CycleMinutes: 10},
		Backup:       BackupConfig{Enabled: true, Dir: "backups", Interval: 24 * time.Hour, KeepDays: 14},
		RateLimit: RateLimitConfig{
			Enabled:                true,
			LoginAttemptsPerMinute: 10,
			PacketsPerSecond:       60,
			AttackTolerance:        125,
		},
	}
}
