package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/l1jgo/server/internal/chatlog"
	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/core/ecs"
	"github.com/l1jgo/server/internal/core/event"
	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/dialog"
	"github.com/l1jgo/server/internal/guard"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/itemflow"
	gonet "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/system"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func main() {
	start := run
	if args := os.Args[1:]; len(args) > 0 {
		start = func() error { return runCommand(args, os.Stdin, os.Stdout) }
	}
	if err := start(); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
}

// ── Startup display helpers ────────────────────────────────────────

func printBanner(serverName string, serverID int) {
	fmt.Println()
	fmt.Println("\033[36;1m  ┌───────────────────────────────────────────┐\033[0m")
	fmt.Println("\033[36;1m  │\033[0m           L1JGO-Whale  v0.3.32           \033[36;1m│\033[0m")
	fmt.Println("\033[36;1m  │\033[0m      天堂 3.80C · Go 遊戲伺服器           \033[36;1m│\033[0m")
	fmt.Println("\033[36;1m  └───────────────────────────────────────────┘\033[0m")
	fmt.Println()
	fmt.Printf("  \033[1m伺服器:\033[0m %s \033[90m(編號: %d)\033[0m\n\n", serverName, serverID)
}

func printSection(title string) {
	// Use rune count for CJK width calculation (each CJK char = 2 columns)
	displayWidth := 0
	for _, r := range title {
		if r > 0x7F {
			displayWidth += 2
		} else {
			displayWidth++
		}
	}
	lineLen := 46 - displayWidth - 1
	if lineLen < 3 {
		lineLen = 3
	}
	fmt.Printf("  \033[33m── %s %s\033[0m\n", title, strings.Repeat("─", lineLen))
}

func printStat(label string, count int) {
	numStr := fmt.Sprintf("%d", count)
	// Use display width for CJK characters
	displayWidth := 0
	for _, r := range label {
		if r > 0x7F {
			displayWidth += 2
		} else {
			displayWidth++
		}
	}
	dotsLen := 42 - displayWidth - len(numStr)
	if dotsLen < 3 {
		dotsLen = 3
	}
	fmt.Printf("  %s \033[90m%s\033[0m \033[32m%s\033[0m\n", label, strings.Repeat("·", dotsLen), numStr)
}

func printOK(msg string) {
	fmt.Printf("  \033[32m✓\033[0m %s\n", msg)
}

func printReady(msg string) {
	fmt.Printf("  \033[32m▶\033[0m %s\n", msg)
}

// ── Main server logic ─────────────────────────────────────────────

func run() (runErr error) {
	// 1. Load config
	cfgPath := configPath()
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	// 初始化客戶端文字編碼（Big5 或 GBK）
	packet.InitEncoding(cfg.Character.ClientLanguageCode)

	// 2. Init logger
	log, closeLog, err := newLogger(cfg.Logging)
	if err != nil {
		return fmt.Errorf("init logger: %w", err)
	}
	defer closeLog()
	defer func() {
		if runErr != nil {
			log.Error("伺服器因錯誤停止", zap.Error(runErr))
		}
	}()
	warnUnknownKeys(log, cfgPath, cfg.UnknownKeys)

	_, stopProfiling, err := serveProfiling(os.Getenv(pprofEnv), log)
	if err != nil {
		return err
	}
	defer stopProfiling()

	printBanner(cfg.Server.Name, cfg.Server.ID)

	// 3. Connect to PostgreSQL and run migrations
	printSection("資料庫")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	db, err := persist.NewDB(ctx, cfg.Database, log)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer db.Close()
	printOK("PostgreSQL 連線成功")

	if err := persist.RunMigrations(ctx, db.Pool); err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	printOK("資料庫遷移完成")
	fmt.Println()

	// 4. Create repositories
	accountRepo := persist.NewAccountRepo(db)
	ipBanRepo := persist.NewIPBanRepo(db)
	charRepo := persist.NewCharacterRepo(db)
	itemRepo := persist.NewItemRepo(db)
	warehouseRepo := persist.NewWarehouseRepo(db)
	walRepo := persist.NewWALRepo(db)
	clanRepo := persist.NewClanRepo(db)
	allianceRepo := persist.NewAllianceRepo(db)
	buffRepo := persist.NewBuffRepo(db)
	questRepo := persist.NewQuestRepo(db)
	houseRepo := persist.NewHouseRepo(db)
	innRepo := persist.NewInnRepo(db)
	raceRepo := persist.NewRaceRepo(db)
	buddyRepo := persist.NewBuddyRepo(db)
	excludeRepo := persist.NewExcludeRepo(db)
	boardRepo := persist.NewBoardRepo(db)
	mailRepo := persist.NewMailRepo(db)
	petRepo := persist.NewPetRepo(db)
	auctionRepo := persist.NewAuctionRepo(db)
	castleRepo := persist.NewCastleRepo(db)

	// 4a. WAL crash recovery — replay unprocessed economic transactions
	{
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		recovered, err := walRepo.RecoverWAL(ctx)
		cancel()
		if err != nil {
			return fmt.Errorf("WAL crash recovery: %w", err)
		}
		if recovered > 0 {
			log.Warn("WAL 崩潰恢復完成", zap.Int("重播筆數", recovered))
		}
	}

	// 5. Create ECS World and game World State
	ecsWorld := ecs.NewWorld()
	worldState := world.NewState()

	// 5a. Load NPC data and spawn NPCs
	printSection("資料載入")

	npcTable, err := data.LoadNpcTable("data/yaml/npc_list.yaml")
	if err != nil {
		return fmt.Errorf("load npc table: %w", err)
	}
	printStat("NPC 模板", npcTable.Count())

	spawnList, err := data.LoadSpawnList("data/yaml/spawn_list.yaml")
	if err != nil {
		return fmt.Errorf("load spawn list: %w", err)
	}
	// 補上 l1j-tw 有而 spawn_list.yaml 少掉的重生點（見檔案說明）
	supplement, err := data.LoadSpawnList("data/yaml/spawn_supplement.yaml")
	if err != nil {
		return fmt.Errorf("load spawn supplement: %w", err)
	}
	spawnList = append(spawnList, supplement...)

	shopTable, err := data.LoadShopTable("data/yaml/shop_list.yaml")
	if err != nil {
		return fmt.Errorf("load shop table: %w", err)
	}
	if !cfg.Gameplay.TestShops {
		spawnList = data.CloseTestShops(spawnList, shopTable)
	}
	printStat("商店", shopTable.Count())

	lightSpawnList, err := data.LoadLightSpawnList("data/yaml/light_spawn_list.yaml")
	if err != nil {
		return fmt.Errorf("load light spawn list: %w", err)
	}
	printStat("路燈點位", len(lightSpawnList))

	timeSpawns, err := data.LoadTimeSpawns("data/yaml/time_spawn.yaml")
	if err != nil {
		return fmt.Errorf("load time spawn: %w", err)
	}

	bossTable, err := data.LoadBossSpawnTable("data/yaml/boss_spawn.yaml", time.Now())
	if err != nil {
		return fmt.Errorf("load boss spawn: %w", err)
	}

	mapDataTable, err := data.LoadMapData("data/yaml/map_list.yaml", "map")
	if err != nil {
		return fmt.Errorf("load map data: %w", err)
	}
	printStat("地圖資料", mapDataTable.Count())

	sprTable, err := data.LoadSprTable("data/yaml/spr_action.yaml")
	if err != nil {
		return fmt.Errorf("load spr table: %w", err)
	}
	printStat("精靈動作", sprTable.Count())

	mobGroupTable, err := data.LoadMobGroupTable("data/yaml/mobgroup_list.yaml")
	if err != nil {
		return fmt.Errorf("load mob group: %w", err)
	}
	printStat("怪物群體", mobGroupTable.Count())

	npcCount := spawnNpcsSafe(worldState, npcTable, spawnList, mapDataTable, sprTable, mobGroupTable, log)
	printStat("NPC 生成", npcCount)

	npcActionTable, err := data.LoadNpcActionTable("data/yaml/npc_action_list.yaml")
	if err != nil {
		return fmt.Errorf("load npc actions: %w", err)
	}
	printStat("NPC 動作", npcActionTable.Count())

	// 動態對話（YAML+HTM 引擎）：掃 data/dialogs/ 子資料夾
	dialogManager := dialog.NewManager()
	if dialogRegs, err := dialog.LoadAll("data/dialogs"); err != nil {
		return fmt.Errorf("load dialogs: %w", err)
	} else {
		dialogManager.SetAll(dialogRegs)
		printStat("動態對話", dialogManager.Count())
	}

	// 5c. Load item templates and shop data
	itemTable, err := data.LoadItemTable(
		"data/yaml/weapon_list.yaml",
		"data/yaml/armor_list.yaml",
		"data/yaml/etcitem_list.yaml",
	)
	if err != nil {
		return fmt.Errorf("load item table: %w", err)
	}
	printStat("道具模板", itemTable.Count())

	itemSets, err := data.LoadItemSetTable("data/yaml/gm_item_sets.yaml", itemTable)
	if err != nil {
		return fmt.Errorf("load gm item sets: %w", err)
	}

	dropTable, err := data.LoadDropTable("data/yaml/drop_list.yaml")
	if err != nil {
		return fmt.Errorf("load drop table: %w", err)
	}
	printStat("掉寶表", dropTable.Count())

	teleportTable, err := data.LoadTeleportTable("data/yaml/teleport_list.yaml")
	if err != nil {
		return fmt.Errorf("load teleport table: %w", err)
	}
	printStat("傳送點", teleportTable.Count())

	teleportHtmlTable, err := data.LoadTeleportHtmlTable("data/yaml/teleport_html.yaml")
	if err != nil {
		return fmt.Errorf("load teleport html: %w", err)
	}
	printStat("傳送選單", teleportHtmlTable.Count())

	portalTable, err := data.LoadPortalTable("data/yaml/portal_list.yaml")
	if err != nil {
		return fmt.Errorf("load portal table: %w", err)
	}
	printStat("傳送門", portalTable.Count())

	randomPortalTable, err := data.LoadRandomPortalTable("data/yaml/portal_random_list.yaml")
	if err != nil {
		return fmt.Errorf("load random portal table: %w", err)
	}
	printStat("隨機傳送門", randomPortalTable.Count())

	skillTable, err := data.LoadSkillTable("data/yaml/skill_list.yaml")
	if err != nil {
		return fmt.Errorf("load skill table: %w", err)
	}
	printStat("技能", skillTable.Count())

	mobSkillTable, err := data.LoadMobSkillTable("data/yaml/mob_skill_list.yaml")
	if err != nil {
		return fmt.Errorf("load mob skill table: %w", err)
	}
	printStat("怪物技能", mobSkillTable.Count())

	polymorphTable, err := data.LoadPolymorphTable("data/yaml/polymorph_list.yaml")
	if err != nil {
		return fmt.Errorf("load polymorph table: %w", err)
	}
	printStat("變身形態", polymorphTable.Count())

	armorSetTable, err := data.LoadArmorSetTable("data/yaml/armor_set_list.yaml")
	if err != nil {
		return fmt.Errorf("load armor set table: %w", err)
	}
	printStat("套裝定義", armorSetTable.Count())

	itemPowerTable, err := data.LoadItemPowerTable("data/yaml/item_power.yaml")
	if err != nil {
		return fmt.Errorf("load item power table: %w", err)
	}
	printStat("物品強化加成", itemPowerTable.Count())

	itemMakingTable, err := data.LoadItemMakingTable("data/yaml/item_making_list.yaml")
	if err != nil {
		return fmt.Errorf("load item making table: %w", err)
	}
	printStat("製作配方", itemMakingTable.Count())

	npcScriptTable, err := data.LoadNpcScriptTable("data/yaml/npc_scripts.yaml", "data/yaml/npc_quest_scripts.yaml", "data/yaml/item_scripts.yaml")
	if err != nil {
		return fmt.Errorf("load npc scripts: %w", err)
	}
	printStat("NPC 動作腳本", npcScriptTable.Count())

	treasureBoxTable, err := data.LoadTreasureBoxTable("data/yaml/treasure_box.yaml")
	if err != nil {
		return fmt.Errorf("load treasure box: %w", err)
	}
	printStat("寶箱", treasureBoxTable.Count())

	fireCrystalTable, err := data.LoadFireCrystalTable("data/yaml/fire_crystal_list.yaml")
	if err != nil {
		return fmt.Errorf("load fire crystal table: %w", err)
	}
	printStat("火結晶表", fireCrystalTable.Count())

	fireSmithRecipeTable, err := data.LoadFireSmithRecipeTable("data/yaml/firesmith_recipe_list.yaml")
	if err != nil {
		return fmt.Errorf("load firesmith recipe table: %w", err)
	}
	printStat("火神合成配方", fireSmithRecipeTable.Count())

	resolventTable, err := data.LoadResolventTable("data/yaml/resolvent_list.yaml")
	if err != nil {
		return fmt.Errorf("load resolvent table: %w", err)
	}
	printStat("溶解表", resolventTable.Count())

	spellbookReqs, err := data.LoadSpellbookReqTable("data/yaml/spellbook_level_req.yaml")
	if err != nil {
		return fmt.Errorf("load spellbook reqs: %w", err)
	}
	printStat("魔法書需求", spellbookReqs.Count())

	buffIconTable, err := data.LoadBuffIconTable("data/yaml/buff_icon_map.yaml")
	if err != nil {
		return fmt.Errorf("load buff icons: %w", err)
	}
	printStat("Buff圖示", buffIconTable.Count())

	npcServiceTable, err := data.LoadNpcServiceTable("data/yaml/npc_services.yaml")
	if err != nil {
		return fmt.Errorf("load npc services: %w", err)
	}
	printStat("NPC服務", npcServiceTable.Count())

	petTypeTable, err := data.LoadPetTypeTable("data/yaml/pet_types.yaml")
	if err != nil {
		return fmt.Errorf("load pet types: %w", err)
	}
	printStat("寵物種類", petTypeTable.Count())

	petItemTable, err := data.LoadPetItemTable("data/yaml/pet_items.yaml")
	if err != nil {
		return fmt.Errorf("load pet items: %w", err)
	}
	printStat("寵物裝備", petItemTable.Count())

	dollTable, err := data.LoadDollTable("data/yaml/dolls.yaml")
	if err != nil {
		return fmt.Errorf("load dolls: %w", err)
	}
	printStat("魔法娃娃", dollTable.Count())

	hierarchTable, err := data.LoadHierarchTable("data/yaml/hierarchs.yaml")
	if err != nil {
		return fmt.Errorf("load hierarchs: %w", err)
	}
	printStat("隨身祭司", hierarchTable.Count())

	teleportPageTable, err := data.LoadTeleportPageTable("data/yaml/npc_teleport_page.yaml")
	if err != nil {
		return fmt.Errorf("load teleport pages: %w", err)
	}
	printStat("分頁傳送", teleportPageTable.Count())

	weaponSkillTable, err := data.LoadWeaponSkillTable("data/yaml/weapon_skill.yaml")
	if err != nil {
		return fmt.Errorf("load weapon skills: %w", err)
	}
	printStat("武器技能", weaponSkillTable.Count())

	doorTable, err := data.LoadDoorTable("data/yaml/door_gfx.yaml", "data/yaml/door_spawn.yaml")
	if err != nil {
		return fmt.Errorf("load door table: %w", err)
	}
	doorCount := spawnDoors(worldState, doorTable)
	printStat("門", doorCount)

	itemBoxTable, err := data.LoadItemBoxTable("data/yaml/item_box.yaml")
	if err != nil {
		return fmt.Errorf("load item box: %w", err)
	}
	printStat("物品箱", itemBoxTable.Count())

	itemUpgradeTable, err := data.LoadItemUpgradeTable("data/yaml/item_upgrade.yaml")
	if err != nil {
		return fmt.Errorf("load item upgrade: %w", err)
	}
	printStat("物品升級", itemUpgradeTable.Count())

	itemVIPTable, err := data.LoadItemVIPTable("data/yaml/item_vip.yaml")
	if err != nil {
		return fmt.Errorf("load item vip: %w", err)
	}
	printStat("VIP物品", itemVIPTable.Count())

	npcChatTable, err := data.LoadNpcChatTable("data/yaml/npc_chat.yaml")
	if err != nil {
		return fmt.Errorf("load npc chat: %w", err)
	}
	printStat("NPC聊天", npcChatTable.Count())

	houseTable, err := data.LoadHouseTable("data/yaml/house_list.yaml")
	if err != nil {
		return fmt.Errorf("load house table: %w", err)
	}
	printStat("住宅", houseTable.Count())

	townTable, err := data.LoadTownTable("data/yaml/town_list.yaml")
	if err != nil {
		return fmt.Errorf("load town table: %w", err)
	}
	printStat("村莊", townTable.Count())

	// 旅館房間載入
	innRooms, err := loadInnRooms(ctx, innRepo)
	if err != nil {
		return fmt.Errorf("load inn rooms: %w", err)
	}
	printStat("旅館房間", len(innRooms))

	questData, err := data.LoadQuestTable("data/yaml/quests.yaml")
	if err != nil {
		return fmt.Errorf("load quest table: %w", err)
	}
	printStat("任務範本", questData.Count())

	dungeonTable, err := data.LoadDungeonTable("data/yaml/quest_dungeons.yaml")
	if err != nil {
		return fmt.Errorf("load dungeon table: %w", err)
	}
	printStat("副本定義", dungeonTable.Count())

	trapData, err := data.LoadTrapData("data/yaml")
	if err != nil {
		return fmt.Errorf("load trap data: %w", err)
	}
	printStat("陷阱範本", len(trapData.Templates))
	printStat("陷阱生成點", len(trapData.Spawns))

	beginnerItems, err := data.LoadBeginnerItemTable("data/yaml/beginner_items.yaml", itemTable)
	if err != nil {
		return fmt.Errorf("load beginner items: %w", err)
	}

	loginRelocations, err := data.LoadLoginRelocationTable("data/yaml/getback_restart.yaml")
	if err != nil {
		return fmt.Errorf("load getback_restart: %w", err)
	}
	printStat("登入傳送點", loginRelocations.Count())

	castleTable, err := data.LoadCastleTable("data/yaml/castles.yaml")
	if err != nil {
		return fmt.Errorf("load castles: %w", err)
	}
	printStat("城堡", castleTable.Count())

	warGiftTable, err := data.LoadWarGiftTable("data/yaml/castle_war_gifts.yaml")
	if err != nil {
		return fmt.Errorf("load war gifts: %w", err)
	}
	printStat("攻城禮物", warGiftTable.Count())

	// 5d-1. 建立陷阱管理器（tile-based O(1) 查詢）
	trapMgr := world.NewTrapManager(trapData, mapDataTable)
	printStat("陷阱實例", trapMgr.Count())

	// 5b. 遊戲規則計算入口（戰鬥、升級、道具、怪物 AI 等，全部是 Go 實作）
	rulesEngine := scripting.NewEngine(log)
	printOK("遊戲規則載入完成")

	// 5d. Load clans from DB
	clanCount, err := loadClans(ctx, worldState, clanRepo)
	if err != nil {
		return fmt.Errorf("load clans: %w", err)
	}
	printStat("血盟", clanCount)
	clanMatching := handler.NewClanMatchingManager(persist.NewClanMatchingRepo(db), log)
	if err := clanMatching.Load(ctx); err != nil {
		return fmt.Errorf("load clan matching: %w", err)
	}

	// 5e. Initialize item ObjectID counter from DB to avoid collisions
	maxObjID, err := itemRepo.MaxObjID(ctx)
	if err != nil {
		return fmt.Errorf("query max obj_id: %w", err)
	}
	if maxObjID >= 500_000_000 {
		world.SetItemObjIDStart(maxObjID)
	}

	// 5f. Initialize emblem ID counter from DB and ensure emblem directory exists
	maxEmblemID, err := clanRepo.MaxEmblemID(ctx)
	if err != nil {
		return fmt.Errorf("query max emblem_id: %w", err)
	}
	if maxEmblemID > 0 {
		world.SetEmblemIDStart(maxEmblemID)
	}
	if err := os.MkdirAll("emblem", 0755); err != nil {
		return fmt.Errorf("create emblem dir: %w", err)
	}
	fmt.Println()

	// 6. Create packet handler registry and register handlers
	pktReg := packet.NewRegistry(log)
	allianceMgr := handler.NewAllianceManager()
	if allianceCount, err := loadAlliances(ctx, allianceMgr, allianceRepo); err != nil {
		return fmt.Errorf("load alliances: %w", err)
	} else {
		printStat("血盟聯盟", allianceCount)
	}
	deps := &handler.Deps{
		AccountRepo:      accountRepo,
		IPBans:           ipBanRepo,
		CharRepo:         charRepo,
		ItemRepo:         itemRepo,
		Config:           cfg,
		Log:              log,
		World:            worldState,
		Scripting:        rulesEngine,
		NpcActions:       npcActionTable,
		Items:            itemTable,
		Shops:            shopTable,
		Drops:            dropTable,
		Teleports:        teleportTable,
		TeleportHtml:     teleportHtmlTable,
		Portals:          portalTable,
		RandomPortals:    randomPortalTable,
		Skills:           skillTable,
		Npcs:             npcTable,
		MobSkills:        mobSkillTable,
		MapData:          mapDataTable,
		Polys:            polymorphTable,
		ArmorSets:        armorSetTable,
		ItemPowers:       itemPowerTable,
		ItemSets:         itemSets,
		Spawns:           append(spawnList, bossTable.SpawnEntries()...),
		SprTable:         sprTable,
		WarehouseRepo:    warehouseRepo,
		WALRepo:          walRepo,
		ClanRepo:         clanRepo,
		AllianceRepo:     allianceRepo,
		BuffRepo:         buffRepo,
		Doors:            doorTable,
		ItemMaking:       itemMakingTable,
		NpcScripts:       npcScriptTable,
		TreasureBoxes:    treasureBoxTable,
		FireCrystals:     fireCrystalTable,
		FireSmithRecipes: fireSmithRecipeTable,
		Resolvents:       resolventTable,
		SpellbookReqs:    spellbookReqs,
		BuffIcons:        buffIconTable,
		NpcServices:      npcServiceTable,
		QuestRepo:        questRepo,
		BuddyRepo:        buddyRepo,
		ExcludeRepo:      excludeRepo,
		BoardRepo:        boardRepo,
		MailRepo:         mailRepo,
		PetRepo:          petRepo,
		Furniture:        persist.NewFurnitureRepo(db),
		PetTypes:         petTypeTable,
		PetItems:         petItemTable,
		Dolls:            dollTable,
		Hierarchs:        hierarchTable,
		TeleportPages:    teleportPageTable,
		WeaponSkills:     weaponSkillTable,
		ItemBoxes:        itemBoxTable,
		ItemUpgrades:     itemUpgradeTable,
		ItemVIPs:         itemVIPTable,
		NpcChats:         npcChatTable,
		MobGroups:        mobGroupTable,
		Houses:           houseTable,
		Towns:            townTable,
		HouseRepo:        houseRepo,
		InnRepo:          innRepo,
		InnRooms:         innRooms,
		QuestData:        questData,
		ClanMatching:     clanMatching,
		Alliances:        allianceMgr,
		TrapMgr:          trapMgr,
		Castles:          castleTable,
		LoginRelocations: loginRelocations,
		BeginnerItems:    beginnerItems,
		WarGifts:         warGiftTable,
		CastleRepo:       castleRepo,
		Dialogs:          dialogManager,
	}
	if cfg.ItemFlow.Enabled {
		deps.ItemFlow = itemflow.New(persist.NewItemFlowRepo(db), log, cfg.ItemFlow.RetentionDays)
		deps.ItemFlow.Skip, deps.ItemFlow.Junk = system.RoutineFlow(itemTable), system.JunkFlow(itemTable, shopTable)
	}
	if cfg.ChatLog.Enabled {
		deps.ChatLog = chatlog.New(persist.NewChatLogRepo(db), log, cfg.ChatLog.Whispers, cfg.ChatLog.RetentionDays)
	}
	handler.RegisterAll(pktReg, deps)
	handler.SetShowNpcID(cfg.Debug.ShowNpcID)
	// 註冊 YAML 對話的 live dialog renderer（必須在 deps 建構後）
	handler.SetDialogManagerForLive(deps)

	// 7. Create network server
	pktPerSec, loginsPerMin := 0, 0
	if cfg.RateLimit.Enabled {
		pktPerSec, loginsPerMin = cfg.RateLimit.PacketsPerSecond, cfg.RateLimit.LoginAttemptsPerMinute
	}
	deps.Logins = handler.NewLoginWorker(deps, loginsPerMin)
	netServer, err := gonet.NewServer(
		cfg.Network.BindAddress,
		cfg.Network.InQueueSize,
		cfg.Network.OutQueueSize,
		pktPerSec,
		log,
	)
	if err != nil {
		return fmt.Errorf("net server: %w", err)
	}
	netServer.SetTimeouts(cfg.Network.WriteTimeout, cfg.Network.LoginTimeout)
	netServer.SetConnLimits(cfg.Network.MaxConnections, cfg.Network.MaxConnectionsPerIP)
	// 綁定監聽埠後、開始接受連線前，取得在線狀態租約並清除上次當機殘留的「在線」旗標。
	// 先綁埠：同一台機器重複啟動時第二個行程會在綁埠失敗，不會動到資料庫。
	onlineCtx, stopOnline := context.WithTimeout(context.Background(), 10*time.Second)
	onlineLease, staleOnline, err := accountRepo.BeginOnlineState(onlineCtx)
	bannedIPs, ipErr := ipBanRepo.IPs(onlineCtx)
	stopOnline()
	if err != nil {
		netServer.Shutdown()
		return fmt.Errorf("initialize account online state: %w", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := onlineLease.Close(ctx); err != nil {
			log.Warn("清除在線狀態失敗，下次啟動時會再清除", zap.Error(err))
		}
	}()
	if ipErr != nil {
		netServer.Shutdown()
		return fmt.Errorf("load ip bans: %w", ipErr)
	}
	netServer.SetBannedIPs(bannedIPs)
	if staleOnline > 0 {
		log.Info("已清除上次未正常離線的帳號在線狀態", zap.Int64("帳號數", staleOnline))
	}
	go guard.Run(log, "接受新連線", netServer.AcceptLoop)

	// 8. Create event bus, session store, and systems
	eventBus := event.NewBus()
	sessStore := gonet.NewSessionStore()
	sessStore.Gather = worldState.DeliverEchoes
	runner := coresys.NewRunner()
	// Phase 0: Input — 註冊到 Runner，並由 inputPoll 以 2ms 頻率高頻驅動
	// （透過 Runner.TickPhase 在系統 tick 之間只跑 Phase 0，消除 0~200ms 的輸入延遲）
	inputSys := system.NewInputSystem(netServer, pktReg, sessStore, cfg.Network.MaxPacketsPerTick, accountRepo, charRepo, itemRepo, buffRepo, worldState, mapDataTable, petRepo, log)
	inputSys.SetLogins(deps.Logins)
	inputSys.SetItemFlow(deps.ItemFlow)
	inputSys.SetIdleTimeout(cfg.Network.IdleTimeout)
	runner.Register(inputSys)
	deps.WorldLeaver = inputSys // 切換角色與斷線共用離開世界的流程
	deps.Sessions = inputSys
	shutdownSys := system.NewShutdownSystem(worldState)
	deps.Shutdown = shutdownSys
	runner.Register(shutdownSys)
	runner.Register(system.NewAnnounceSystem(worldState, cfg.Announcement))
	banWatch := system.NewBanWatchSystem(inputSys, system.FetchBans(accountRepo, ipBanRepo), log)
	runner.Register(banWatch)
	// Phase 1: Event dispatch (double-buffer swap + deliver previous tick's events)
	runner.Register(system.NewEventDispatchSystem(eventBus))
	// Phase 1: 卷軸延遲傳送（特效後延遲 1 tick 執行傳送）
	runner.Register(system.NewScrollTeleportSystem(worldState, deps))
	// Phase 1: 製作交易視窗延遲物品發送（S_Trade 後 1 tick 發送 S_TradeAddItem）
	runner.Register(system.NewCraftTradeSystem(worldState, deps))
	// Wire event bus into handler deps (for EntityKilled emission, etc.)
	deps.Bus = eventBus
	// Subscribe to game events (proves event bus pipeline end-to-end)
	event.Subscribe(eventBus, func(ev event.EntityKilled) {
		log.Debug("event: EntityKilled",
			zap.Uint64("killer_session", ev.KillerSessionID),
			zap.Int32("npc_template", ev.NpcTemplateID),
			zap.Int32("exp", ev.ExpGained),
		)
	})
	event.Subscribe(eventBus, func(ev event.PlayerDied) {
		log.Debug("event: PlayerDied",
			zap.Int32("char_id", ev.CharID),
			zap.Int16("map", ev.MapID),
		)
	})
	event.Subscribe(eventBus, func(ev event.PlayerKilled) {
		log.Info("event: PlayerKilled (PK)",
			zap.Int32("killer", ev.KillerCharID),
			zap.Int32("victim", ev.VictimCharID),
			zap.Int16("map", ev.MapID),
		)
	})

	// 交易系統（直接呼叫，非 Phase 系統）
	deps.Trade = system.NewTradeSystem(deps)
	// 隊伍系統（直接呼叫，非 Phase 系統）
	deps.Party = system.NewPartySystem(deps)
	// 血盟系統（直接呼叫，非 Phase 系統）
	deps.Clan = system.NewClanSystem(deps)
	// 裝備系統（直接呼叫，非 Phase 系統）
	deps.Equip = system.NewEquipSystem(deps)
	// 物品使用系統（直接呼叫，非 Phase 系統）
	deps.ItemUse = system.NewItemUseSystem(deps)
	// 信件系統（直接呼叫，非 Phase 系統）
	deps.Mail = system.NewMailSystem(deps)
	// 商店系統（直接呼叫，非 Phase 系統）
	deps.Shop = system.NewShopSystem(deps)
	// 製作系統（直接呼叫，非 Phase 系統）
	deps.Craft = system.NewCraftSystem(deps)
	// NPC 動作腳本（製作、任務步驟、有條件的傳送）
	deps.NpcScript = system.NewNpcScriptSystem(deps)
	// 物品地面操作系統（銷毀、掉落、撿取）
	deps.ItemGround = system.NewItemGroundSystem(deps)
	// 共用給物品系統（堆疊、背包限制、封包通知）
	deps.ItemCreate = system.NewItemCreateSystem(deps)
	// 寵物生命週期系統（召喚/收回/解放/死亡/經驗/指令）
	deps.PetLife = system.NewPetSystem(deps)
	// 魔法娃娃系統（召喚/解散/屬性加成）
	deps.DollMgr = system.NewDollSystem(deps)
	// 隨身祭司系統（召喚/解散/自動增益）
	deps.HierarchMgr = system.NewHierarchSystem(deps)
	// 寵物比賽系統（報名/比賽/獎勵）
	deps.PetMatch = system.NewPetMatchSystem(deps)
	// 任務動作系統（直接呼叫，非 Phase 系統）
	deps.Quest = system.NewQuestSystem(deps)
	// 陷阱觸發系統（直接呼叫，非 Phase 系統）
	deps.Trap = system.NewTrapSystem(deps)
	// 倉庫系統（直接呼叫，非 Phase 系統）
	deps.Warehouse = system.NewWarehouseSystem(deps)
	// PvP 系統（直接呼叫，非 Phase 系統）
	deps.PvP = system.NewPvPSystem(deps)
	// 魔法商店系統（直接呼叫，非 Phase 系統）
	deps.SpellShopMgr = system.NewSpellShopSystem(deps)
	// GM 命令系統（直接呼叫，非 Phase 系統）
	deps.GMCmd = system.NewGMCommandSystem(deps)
	// 個人商店交易系統（直接呼叫，非 Phase 系統）
	deps.PrivShop = system.NewPrivateShopSystem(deps)
	// 城堡管理系統（直接呼叫，非 Phase 系統）
	castleSys := system.NewCastleSystem(deps)
	deps.Castle = castleSys
	// 戰爭系統：宣戰等由封包直接呼叫；每 tick 檢查模擬戰 240 分鐘到期
	warSys := system.NewWarSystem(deps)
	deps.War = warSys
	runner.Register(warSys)

	// Phase 2: Game logic
	combatSys := system.NewCombatSystem(deps)
	deps.Combat = combatSys
	runner.Register(combatSys)
	skillSys := system.NewSkillSystem(deps)
	deps.Skill = skillSys
	runner.Register(skillSys)
	deathSys := system.NewDeathSystem(deps)
	deps.Death = deathSys
	polySys := system.NewPolymorphSystem(deps)
	deps.Polymorph = polySys
	npcSvcSys := system.NewNpcServiceSystem(deps)
	deps.NpcSvc = npcSvcSys
	charResetSys := system.NewCharResetSystem(deps)
	deps.CharReset = charResetSys
	statAllocSys := system.NewStatAllocSystem(deps)
	deps.StatAlloc = statAllocSys
	marriageSys := system.NewMarriageSystem(deps)
	deps.Marriage = marriageSys
	innSys := system.NewInnSystem(deps)
	deps.Inn = innSys
	summonSys := system.NewSummonSystem(deps)
	deps.Summon = summonSys
	runner.Register(system.NewBuffTickSystem(worldState, deps))
	runner.Register(system.NewNpcRespawnSystem(worldState, mapDataTable, deps))
	bossSys := system.NewBossSpawnSystem(worldState, mapDataTable, deps, bossTable)
	printStat("Boss 重生點", bossSys.Count())
	runner.Register(bossSys)

	// 食人妖精賽跑（奇岩賽場）
	raceSys := system.NewBugBearRaceSystem(worldState, mapDataTable, deps, raceRepo)
	{
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := raceSys.Load(ctx)
		cancel()
		if err != nil {
			return fmt.Errorf("load race rounds: %w", err)
		}
	}
	deps.Race = raceSys
	runner.Register(raceSys)
	runner.Register(system.NewTimeSpawnSystem(worldState, mapDataTable, deps, timeSpawns))
	runner.Register(system.NewNpcAISystem(worldState, deps))
	runner.Register(system.NewCompanionAISystem(worldState, deps))
	// Phase 3: Post-update
	regenSys := system.NewRegenSystem(worldState, rulesEngine, houseTable, cfg)
	// 水下、魔族神殿、古代空間每次回血判定會扣 HP（Java HpRegeneration）
	regenSys.SetEnvDrain(func(mapID int16) bool {
		info := mapDataTable.GetInfo(mapID)
		return info != nil && info.Underwater
	}, func(p *world.PlayerInfo) { deathSys.KillPlayer(p, "環境傷害（水中等）") })
	runner.Register(regenSys)
	runner.Register(system.NewWeatherSystem(worldState, cfg.World))
	runner.Register(system.NewLightSpawnSystem(worldState, lightSpawnList, npcTable, log))
	mapTimerSys := system.NewMapTimerSystem(worldState, deps)
	deps.MapTimer = mapTimerSys
	runner.Register(mapTimerSys)
	hauntedHouseSys := system.NewHauntedHouseSystem(worldState, deps)
	deps.HauntedHouse = hauntedHouseSys
	polyRaceSys := system.NewPolyRaceSystem(worldState, deps)
	deps.PolyRace = polyRaceSys
	inputSys.SetPolyRace(polyRaceSys)
	runner.Register(polyRaceSys)
	townSys := system.NewTownSystem(worldState, deps, persist.NewTownRepo(db))
	{
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := townSys.Load(ctx)
		cancel()
		if err != nil {
			return fmt.Errorf("load towns: %w", err)
		}
	}
	deps.Town = townSys
	runner.Register(townSys)
	runner.Register(system.NewElementalStoneSystem(worldState, deps))
	inputSys.SetHauntedHouse(hauntedHouseSys)
	runner.Register(hauntedHouseSys)
	questWorldSys := system.NewQuestWorldSystem(worldState, dungeonTable, deps)
	deps.QuestWorld = questWorldSys
	inputSys.SetQuestWorld(questWorldSys)
	runner.Register(questWorldSys)
	dragonSlayerSys := system.NewDragonSlayerSystem(deps)
	{
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := dragonSlayerSys.Load(ctx, persist.NewDragonRepo(db))
		cancel()
		if err != nil {
			return fmt.Errorf("load dragon portals: %w", err)
		}
	}
	deps.DragonSlayer = dragonSlayerSys
	{
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		placed, err := handler.RestoreFurniture(ctx, deps)
		cancel()
		if err != nil {
			return fmt.Errorf("load furniture: %w", err)
		}
		log.Info("盟屋家具已擺回原位", zap.Int("數量", placed))
	}
	runner.Register(dragonSlayerSys)
	runner.Register(system.NewNpcChatSystem(worldState, deps))
	runner.Register(system.NewGroundItemSystem(worldState))
	runner.Register(system.NewGroundEffectSystem(worldState, deps))
	runner.Register(system.NewPartyRefreshSystem(worldState, deps, 10)) // 10 ticks = 2 seconds
	runner.Register(system.NewLiveDialogSystem(worldState))             // 動態 HTML 對話即時更新（@dynamic 路徑）
	rankingSys := system.NewRankingSystem(worldState, deps)
	deps.Ranking = rankingSys
	runner.Register(rankingSys)
	auctionSys := system.NewAuctionSystem(worldState, deps, auctionRepo)
	deps.Auction = auctionSys
	runner.Register(auctionSys)
	deps.Fishing = system.NewFishingSystem(deps)
	runner.Register(system.NewTrapRespawnSystem(trapMgr))
	runner.Register(system.NewCastleWarTickSystem(deps.Castle))
	runner.Register(system.NewVisibilitySystem(worldState, deps))
	// Phase 5: Output — flush buffered packets to TCP
	runner.Register(system.NewOutputSystem(sessStore))
	// Phase 4: Persistence (auto-save interval from config)
	persistSys := system.NewPersistenceSystem(worldState, charRepo, itemRepo, buffRepo, walRepo, log, cfg.Persistence.BatchIntervalTicks)
	runner.Register(persistSys)
	if deps.ItemFlow != nil {
		runner.Register(system.NewItemFlowSystem(deps.ItemFlow, worldState))
	}
	// Phase 6: Cleanup
	runner.Register(system.NewCleanupSystem(ecsWorld))

	// 在背景定期備份資料庫；放在關閉連線池之前停止
	defer startBackups(cfg.Backup, db, log)()
	defer purgeClanHistory(persist.NewWarehouseRepo(db), log)()
	defer banWatch.Start()()

	// 9. Start game loop
	shutdownCh := make(chan os.Signal, 1)
	signal.Notify(shutdownCh, syscall.SIGINT, syscall.SIGTERM)

	// 雙頻率遊戲迴圈（架構合規）：
	// - systemTicker (200ms)：runner.Tick() 執行全 Phase 0-6
	// - inputPoll (2ms)：runner.TickPhase(PhaseInput) 只執行 Phase 0
	// Phase 0 高頻運行讓封包處理延遲從 0~200ms 降至 0~2ms（超越 Java 的 ~10ms）。
	// Phase 1-6 維持 200ms 頻率，所有 tick 計數邏輯（Buff、回血、AI）不受影響。
	// tick 或輸入階段太久時，記錄那一圈各 System 花的時間作為效能優化的依據
	runner.OnSlowTick(slowTick, func(t coresys.SlowTick) {
		var gc debug.GCStats
		debug.ReadGCStats(&gc)
		log.Warn("遊戲迴圈超時", slowFields(t, gc.LastGC, time.Now())...)
	})

	// Display server ready section
	printSection("伺服器就緒")
	printReady(fmt.Sprintf("監聽位址 %s", netServer.Addr().String()))
	printReady(fmt.Sprintf("遊戲迴圈啟動 (系統tick: %s, 輸入輪詢: 2ms)", cfg.Network.TickRate))
	fmt.Println()

	defer netServer.Shutdown()
	defer deps.ItemFlow.Close()
	defer deps.ChatLog.Close()
	err = gameLoop{
		runner: runner, tickRate: cfg.Network.TickRate, signals: shutdownCh, shutdown: shutdownSys.Done(), log: log,
		goodbye: func() {
			handler.Announce(worldState, "[公告] 伺服器關閉中。")
			sessStore.ForEach(func(s *gonet.Session) { s.FlushOutput() })
		},
		save: func() {
			persistSys.SaveAllPlayers()
			castleSys.SaveTaxes()
			townSys.SaveSales()
		},
		online:  worldState.PlayerCount,
		kills:   worldState.TakeKills,
		packets: inputSys.TakeCosts,
	}.run()
	log.Info("伺服器已停止")
	return err
}

// loadClans loads all clans and members from DB into world state.
