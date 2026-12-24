package handler

import (
	"github.com/l1jgo/server/internal/chatlog"
	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/core/event"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/dialog"
	"github.com/l1jgo/server/internal/itemflow"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// Deps holds shared dependencies injected into all packet handlers.
type Deps struct {
	AccountRepo      *persist.AccountRepo
	IPBans           *persist.IPBanRepo // 封鎖的 IP
	Logins           *LoginWorker       // 背景驗證帳密；nil = 在主迴圈直接驗證（測試用）
	CharRepo         *persist.CharacterRepo
	ItemRepo         *persist.ItemRepo
	Config           *config.Config
	Log              *zap.Logger
	World            *world.State
	Scripting        *scripting.Engine
	NpcActions       *data.NpcActionTable
	Items            *data.ItemTable
	Shops            *data.ShopTable
	Drops            *data.DropTable
	Teleports        *data.TeleportTable
	TeleportHtml     *data.TeleportHtmlTable
	Portals          *data.PortalTable
	RandomPortals    *data.RandomPortalTable
	Skills           *data.SkillTable
	Npcs             *data.NpcTable
	MobSkills        *data.MobSkillTable
	MapData          *data.MapDataTable
	Polys            *data.PolymorphTable
	ArmorSets        *data.ArmorSetTable
	ItemSets         *data.ItemSetTable   // GM 指令 .itemset 的套裝
	Spawns           []data.SpawnEntry    // 所有重生點，GM 指令 .tospawn 用
	ItemPowers       *data.ItemPowerTable // 物品強化加成（MISS-P1-005，L1ItemPower）
	SprTable         *data.SprTable
	WarehouseRepo    *persist.WarehouseRepo
	WALRepo          *persist.WALRepo
	ItemFlow         *itemflow.Recorder // 道具流向紀錄；nil = 不記錄
	ChatLog          *chatlog.Recorder  // 聊天紀錄；nil = 不記錄
	ClanRepo         *persist.ClanRepo
	AllianceRepo     *persist.AllianceRepo
	BuffRepo         *persist.BuffRepo
	Doors            *data.DoorTable
	ItemMaking       *data.ItemMakingTable
	NpcScripts       *data.NpcScriptTable
	SpellbookReqs    *data.SpellbookReqTable
	BuffIcons        *data.BuffIconTable
	NpcServices      *data.NpcServiceTable
	QuestRepo        *persist.QuestRepo
	BuddyRepo        *persist.BuddyRepo
	ExcludeRepo      *persist.ExcludeRepo
	BoardRepo        *persist.BoardRepo
	MailRepo         *persist.MailRepo
	PetRepo          *persist.PetRepo
	Furniture        *persist.FurnitureRepo // 擺在盟屋的家具
	PetTypes         *data.PetTypeTable
	PetItems         *data.PetItemTable
	Dolls            *data.DollTable
	TeleportPages    *data.TeleportPageTable
	Combat           CombatQueue         // filled after CombatSystem is created
	Skill            SkillManager        // filled after SkillSystem is created
	Death            DeathManager        // filled after DeathSystem is created
	Trade            TradeManager        // filled after TradeSystem is created
	Party            PartyManager        // filled after PartySystem is created
	Clan             ClanManager         // filled after ClanSystem is created
	Summon           SummonManager       // filled after SummonSystem is created
	Polymorph        PolymorphManager    // filled after PolymorphSystem is created
	Equip            EquipManager        // filled after EquipSystem is created
	ItemUse          ItemUseManager      // filled after ItemUseSystem is created
	Mail             MailManager         // filled after MailSystem is created
	Warehouse        WarehouseManager    // filled after WarehouseSystem is created
	PvP              PvPManager          // filled after PvPSystem is created
	Shop             ShopManager         // filled after ShopSystem is created
	Craft            CraftManager        // filled after CraftSystem is created
	NpcScript        NpcScriptManager    // filled after NpcScriptSystem is created
	ItemGround       ItemGroundManager   // filled after ItemGroundSystem is created
	PetLife          PetLifecycleManager // filled after PetSystem is created
	DollMgr          DollManager         // filled after DollSystem is created
	HierarchMgr      HierarchManager     // filled after HierarchSystem is created
	HauntedHouse     HauntedHouseManager // filled after HauntedHouseSystem is created
	PolyRace         PolyRaceManager     // 寵物競速（filled after PolyRaceSystem is created）
	Town             TownManager         // 村莊居民（filled after TownSystem is created）
	Towns            *data.TownTable     // 村莊的落點與 NPC
	DragonSlayer     DragonSlayerManager // filled after DragonSlayerSystem is created
	QuestWorld       QuestWorldManager   // filled after QuestWorldSystem is created (MISS-P0-003)
	WorldLeaver      WorldLeaver         // 離開世界的收拾與存檔（filled after InputSystem is created）
	Sessions         SessionManager      // 踢人與封鎖（filled after InputSystem is created）
	Shutdown         ShutdownManager     // 關機倒數（filled after ShutdownSystem is created）
	PetMatch         PetMatchManager     // filled after PetMatchSystem is created
	Bus              *event.Bus          // event bus for emitting game events (EntityKilled, etc.)
	WeaponSkills     *data.WeaponSkillTable
	FireCrystals     *data.FireCrystalTable
	FireSmithRecipes *data.FireSmithRecipeTable
	Resolvents       *data.ResolventTable
	Ranking          RankingChecker // filled after RankingSystem is created
	ItemBoxes        *data.ItemBoxTable
	TreasureBoxes    *data.TreasureBoxTable
	ItemUpgrades     *data.ItemUpgradeTable
	ItemVIPs         *data.ItemVIPTable
	NpcChats         *data.NpcChatTable
	MobGroups        *data.MobGroupTable
	ShopCn           *data.ShopCnTable
	PowerItems       *data.PowerItemTable
	ItemCreate       ItemCreateManager // filled after ItemCreateSystem is created
	Hierarchs        *data.HierarchTable
	Auction          AuctionManager                       // filled after AuctionSystem is created
	Houses           *data.HouseTable                     // 住宅靜態座標資料
	HouseRepo        *persist.HouseRepo                   // 住宅動態狀態持久化
	InnRepo          *persist.InnRepo                     // 旅館房間持久化
	InnRooms         map[int32]map[int32]*persist.InnRoom // 旅館房間運行時狀態（npcID → roomNum → room）
	Alliances        *AllianceManager                     // 聯盟管理器（啟動時從 DB 載入）
	ClanMatching     *ClanMatchingManager                 // 血盟配對管理器
	QuestData        *data.QuestTable                     // 任務範本 + NPC 對話定義（YAML 載入）
	TrapMgr          *world.TrapManager                   // 陷阱管理器（座標觸發 + 重生）
	Trap             TrapTriggerer                        // 陷阱觸發邏輯（filled after TrapSystem is created）
	Quest            QuestActionHandler                   // 任務動作邏輯（filled after QuestSystem is created）
	NpcSvc           NpcServiceManager                    // NPC 服務邏輯（filled after NpcServiceSystem is created）
	CharReset        CharResetManager                     // 角色重置邏輯（filled after CharResetSystem is created）
	StatAlloc        StatAllocManager                     // 屬性配點邏輯（filled after StatAllocSystem is created）
	Marriage         MarriageManager                      // 結婚/離婚邏輯（filled after MarriageSystem is created）
	Inn              InnManager                           // 旅館租房/退租邏輯（filled after InnSystem is created）
	ShopCnMgr        ShopCnManager                        // 天寶幣商城（filled after ShopCnSystem is created）
	PowerItemMgr     PowerItemManager                     // 強化物品購買（filled after PowerItemSystem is created）
	SpellShopMgr     SpellShopManager                     // 魔法商店（filled after SpellShopSystem is created）
	GMCmd            GMCommandManager                     // GM 命令（filled after GMCommandSystem is created）
	PrivShop         PrivateShopManager                   // 個人商店交易（filled after PrivateShopSystem is created）
	Fishing          FishingManager                       // 釣魚邏輯（filled after FishingSystem is created）
	MapTimer         MapTimerManager                      // 限時地圖計時（filled after MapTimerSystem is created）
	Castles          *data.CastleTable                    // 城堡靜態地理資料
	LoginRelocations *data.LoginRelocationTable           // 登入時強制傳送點（getback_restart）
	BeginnerItems    *data.BeginnerItemTable              // 新角色初始道具（beginner）
	Race             RaceManager                          // 食人妖精賽跑（可為 nil）
	WarGifts         *data.WarGiftTable                   // 攻城戰禮物資料
	CastleRepo       *persist.CastleRepo                  // 城堡動態狀態持久化
	Castle           CastleManager                        // 城堡管理邏輯（filled after CastleSystem is created）
	War              WarManager                           // 戰爭管理邏輯（filled after WarSystem is created）
	Dialogs          *dialog.Manager                      // 動態 HTML 對話註冊表（YAML+HTM 載入）
}

// RegisterAll registers all packet handlers into the registry.
func RegisterAll(reg *packet.Registry, deps *Deps) {
	// Handshake phase
	reg.Register(packet.C_OPCODE_VERSION,
		[]packet.SessionState{packet.StateHandshake},
		func(sess any, r *packet.Reader) {
			HandleVersion(sess.(*net.Session), r, deps)
		},
	)

	// Login phase — BeanFun login (opcode 210) has action byte prefix
	reg.Register(packet.C_OPCODE_SHIFT_SERVER,
		[]packet.SessionState{packet.StateVersionOK},
		func(sess any, r *packet.Reader) {
			HandleAuthBeanFun(sess.(*net.Session), r, deps)
		},
	)
	// Direct login (opcode 119) — no action byte, just account\0 password\0
	reg.Register(packet.C_OPCODE_LOGIN,
		[]packet.SessionState{packet.StateVersionOK},
		func(sess any, r *packet.Reader) {
			HandleAuthDirect(sess.(*net.Session), r, deps)
		},
	)

	// Authenticated phase (character select screen)
	authStates := []packet.SessionState{packet.StateAuthenticated, packet.StateReturningToSelect}

	reg.Register(packet.C_OPCODE_CREATE_CUSTOM_CHARACTER, authStates,
		func(sess any, r *packet.Reader) {
			HandleCreateChar(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_DELETE_CHARACTER, authStates,
		func(sess any, r *packet.Reader) {
			HandleDeleteChar(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_ENTER_WORLD,
		[]packet.SessionState{packet.StateAuthenticated},
		func(sess any, r *packet.Reader) {
			HandleEnterWorld(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_REQUEST_ROLL,
		[]packet.SessionState{packet.StateAuthenticated, packet.StateInWorld, packet.StateReturningToSelect},
		func(sess any, r *packet.Reader) {
			HandleChangeChar(sess.(*net.Session), r, deps)
		},
	)
	// C_CommonClick (opcode 16) — 客戶端收到 LOGOUT 後自動發送，請求角色列表。
	// Java: C_CommonClick.java — 回應 S_CharAmount + S_CharPacks。
	reg.Register(packet.C_OPCODE_COMMON_CLICK, authStates,
		func(sess any, r *packet.Reader) {
			sendCharacterList(sess.(*net.Session), deps)
		},
	)

	// In-world phase
	inWorldStates := []packet.SessionState{packet.StateInWorld}

	reg.Register(packet.C_OPCODE_MOVE, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleMove(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_CHANGE_DIRECTION, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleChangeDirection(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_ATTR, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleAttr(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_DUEL, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleDuel(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_CHAR_RESET, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleCharReset(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_ATTACK, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleAttack(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_FAR_ATTACK, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleFarAttack(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_CHECK_PK, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleCheckPK(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_DIALOG, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleNpcTalk(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_HACTION, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleNpcAction(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_BUY_SELL, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleBuySell(sess.(*net.Session), r, deps)
		},
	)
	// 倉庫密碼（Java: C_Password — 密碼設定/變更/驗證後開倉）
	reg.Register(packet.C_OPCODE_WAREHOUSE_CONTROL, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleWarehousePassword(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_CHAT, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleChat(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_SAY, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleSay(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_CHAT_SWITCH, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleChatSwitch(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_TELL, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleWhisper(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_USE_ITEM, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleUseItem(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_DESTROY_ITEM, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleDestroyItem(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_DROP, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleDropItem(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_GET, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandlePickupItem(sess.(*net.Session), r, deps)
		},
	)
	// C_FIX (118) = C_FixWeaponList in Java — 武器修理列表查詢。
	// 注意：opcode 254 在 Java 中是 C_Windows（書籤排序、地圖計時等），不是武器修理！
	reg.Register(packet.C_OPCODE_FIX, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleFixWeaponList(sess.(*net.Session), r, deps)
		},
	)
	// C_WINDOWS (254) = C_Windows in Java — 書籤排序、地圖計時器、龍門等。
	reg.Register(packet.C_OPCODE_WINDOWS, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleWindows(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_PERSONAL_SHOP, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleSelectList(sess.(*net.Session), r, deps)
		},
	)
	// 個人商店（擺攤）
	reg.Register(packet.C_OPCODE_SHOP, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleShop(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_QUERY_PERSONAL_SHOP, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleQueryPrivateShop(sess.(*net.Session), r, deps)
		},
	)
	// Ship transport
	reg.Register(packet.C_OPCODE_ENTER_SHIP, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleEnterShip(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_RESTART, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleRestart(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_ACTION, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleAction(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_BOOKMARK, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleBookmark(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_DELETE_BOOKMARK, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleDeleteBookmark(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_PLATE, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleBoardOrPlate(sess.(*net.Session), r, deps)
		},
	)
	// Board (bulletin board)
	reg.Register(packet.C_OPCODE_BOARD_LIST, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleBoardBack(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_BOARD_READ, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleBoardRead(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_BOARD_WRITE, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleBoardWrite(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_BOARD_DELETE, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleBoardDelete(sess.(*net.Session), r, deps)
		},
	)

	// Mail
	reg.Register(packet.C_OPCODE_MAIL, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleMail(sess.(*net.Session), r, deps)
		},
	)

	reg.Register(packet.C_OPCODE_TELEPORT, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleTeleport(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_ENTER_PORTAL, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleEnterPortal(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_USE_SPELL, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleUseSpell(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_BUY_SPELL, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleBuySpell(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_BUYABLE_SPELL, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleBuyableSpell(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_SAVEIO, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleCharConfig(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_OPEN, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleOpen(sess.(*net.Session), r, deps)
		},
	)

	// Warehouse: all warehouse ops go through C_BUY_SELL (opcode 161) with resultType 2-9.
	// C_DEPOSIT(56) and C_WITHDRAW(44) are castle treasury opcodes, not warehouse.

	// Castle treasury
	reg.Register(packet.C_OPCODE_TAX, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleTaxRate(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_DEPOSIT, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleCastleDeposit(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_WITHDRAW, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleCastleWithdraw(sess.(*net.Session), r, deps)
		},
	)

	// War（宣戰/投降/休戰）
	reg.Register(packet.C_OPCODE_WAR, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleWar(sess.(*net.Session), r, deps)
		},
	)

	// Party
	// C_WHO_PARTY (230) = C_CreateParty in Java — party invite
	reg.Register(packet.C_OPCODE_WHO_PARTY, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleInviteParty(sess.(*net.Session), r, deps)
		},
	)
	// C_INVITE_PARTY_TARGET (43) = C_Party in Java — query party info
	reg.Register(packet.C_OPCODE_INVITE_PARTY_TARGET, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleWhoParty(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_LEAVE_PARTY, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleLeaveParty(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_BANISH_PARTY, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleBanishParty(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_CHAT_PARTY_CONTROL, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandlePartyControl(sess.(*net.Session), r, deps)
		},
	)

	// Clan
	reg.Register(packet.C_OPCODE_CREATE_PLEDGE, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleCreateClan(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_JOIN_PLEDGE, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleJoinClan(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_LEAVE_PLEDGE, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleLeaveClan(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_BAN_MEMBER, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleBanMember(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_WHO_PLEDGE, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleWhoPledge(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_PLEDGE_WATCH, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandlePledgeWatch(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_RANK_CONTROL, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleRankControl(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_TITLE, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleTitle(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_UPLOAD_EMBLEM, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleEmblemUpload(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_ALT_ATTACK, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleEmblemDownload(sess.(*net.Session), r, deps)
		},
	)

	// Polymorph (monlist dialog input)
	reg.Register(packet.C_OPCODE_HYPERTEXT_INPUT_RESULT, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleHypertextInputResult(sess.(*net.Session), r, deps)
		},
	)

	// Trade
	reg.Register(packet.C_OPCODE_ASK_XCHG, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleAskTrade(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_ADD_XCHG, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleAddTrade(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_ACCEPT_XCHG, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleAcceptTrade(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_CANCEL_XCHG, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleCancelTrade(sess.(*net.Session), r, deps)
		},
	)

	// Buddy / Friend list
	reg.Register(packet.C_OPCODE_QUERY_BUDDY, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleQueryBuddy(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_ADD_BUDDY, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleAddBuddy(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_REMOVE_BUDDY, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleRemoveBuddy(sess.(*net.Session), r, deps)
		},
	)

	// Exclude / Block list
	reg.Register(packet.C_OPCODE_EXCLUDE, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleExclude(sess.(*net.Session), r, deps)
		},
	)

	// Who online
	reg.Register(packet.C_OPCODE_WHO, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleWho(sess.(*net.Session), r, deps)
		},
	)

	// Give item to NPC/Pet
	reg.Register(packet.C_OPCODE_GIVE, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleGiveItem(sess.(*net.Session), r, deps)
		},
	)

	// Pet
	reg.Register(packet.C_OPCODE_CHECK_INVENTORY, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandlePetMenu(sess.(*net.Session), r, deps)
		},
	)
	reg.Register(packet.C_OPCODE_NPC_ITEM_CONTROL, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleUsePetItem(sess.(*net.Session), r, deps)
		},
	)

	// 寵物「攻擊指定」選好目標後的回覆（Java: C_SelectTarget）
	reg.Register(packet.C_OPCODE_SLAVE_CONTROL, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleSelectTarget(sess.(*net.Session), r, deps)
		},
	)

	// GM 傳送到指定玩家身邊（Java: C_CallPlayer）
	reg.Register(packet.C_OPCODE_SUMMON, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleCallPlayer(sess.(*net.Session), r, deps)
		},
	)

	// Mercenary (stub)
	reg.Register(packet.C_OPCODE_MERCENARYARRANGE, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleMercenaryArrange(sess.(*net.Session), r, deps)
		},
	)

	// 結婚系統（Java: C_Propose, opcode 50）
	reg.Register(packet.C_OPCODE_MARRIAGE, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleMarriage(sess.(*net.Session), r, deps)
		},
	)

	// 血盟配對系統（Java: C_ClanMatching, opcode 76）
	reg.Register(packet.C_OPCODE_CLAN_MATCHING, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleClanMatching(sess.(*net.Session), r, deps)
		},
	)

	// 釣魚點擊（Java: C_FishClick, opcode 62 — 與 C_OPCODE_THROW 共用）
	reg.Register(packet.C_OPCODE_THROW, inWorldStates,
		func(sess any, r *packet.Reader) {
			HandleFishClick(sess.(*net.Session), r, deps)
		},
	)

	// Always allowed (any active state)
	aliveStates := []packet.SessionState{
		packet.StateVersionOK, packet.StateAuthenticated,
		packet.StateInWorld, packet.StateReturningToSelect,
	}
	reg.Register(packet.C_OPCODE_ALIVE, aliveStates,
		func(sess any, r *packet.Reader) {
			// Java: C_KeepALIVE sends S_GameTime to keep client time synced (day/night cycle).
			s := sess.(*net.Session)
			if s.State() == packet.StateInWorld {
				sendGameTime(s, world.GameTimeNow().Seconds())
			}
		},
	)
	reg.Register(packet.C_OPCODE_QUIT, aliveStates,
		func(sess any, r *packet.Reader) {
			HandleQuit(sess.(*net.Session), r, deps)
		},
	)
}
