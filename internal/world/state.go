package world

import (
	"maps"
	"math"
	"math/rand"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/charcalc"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/parallel"
)

// StatBlock 是一組能力值與 HP/MP 上限。
type StatBlock struct {
	Str, Dex, Con, Wis, Intel, Cha int16
	MaxHP, MaxMP                   int32
}

// ResetOriginal 是角色重置前的狀態（不含裝備與 buff 加成）。
type ResetOriginal struct {
	StatBlock
	Level  int16
	HP, MP int32
}

// SetInitial 記下創角時分配的能力，並重算它的加成。
func (p *PlayerInfo) SetInitial(s charcalc.InitialStats) {
	p.Initial, p.InitBonus = s, s.Bonus(int(p.ClassType))
}

// ChannelsOff 記錄哪些聊天頻道被玩家關掉，零值是全部開啟。
type ChannelsOff struct {
	World, Whisper, Trade, Clan, Party bool
}

// PlayerInfo holds in-memory data for a player currently in-world.
// Accessed only from the game loop goroutine — no locks needed.
type PlayerInfo struct {
	// 找附近的人、廣播時每個人都要讀的欄位放在一起，剛好一條快取線（64 位元組），不要從中間插入別的欄位。
	// 每個人一份，整個結構剛好 2,048 位元組（Go 配置記憶體的一級），再大就會多佔 256；小的欄位請補進同樣大小的那一組。
	SessionID uint64
	Session   *net.Session
	CharID    int32 // DB ID, used as object ID in packets
	X         int32
	Y         int32
	ShowID    int32
	MapID     int16
	Heading   int16
	Level     int16
	Sex       int16 // 0=male, 1=female
	ClassID   int32 // GFX
	Invisible bool  // true when under Invisibility
	Dead      bool  // true when HP <= 0, waiting for restart
	Known     *KnownEntities

	Name                      string
	Title                     string
	Lawful                    int32
	ClanID                    int32
	ClanName                  string
	ClanRank                  int16
	ClassType                 int16 // 0=Prince, 1=Knight, 2=Elf, 3=Wizard, 4=DarkElf, 5=DragonKnight, 6=Illusionist
	ElfAttr                   int16 // Java getElfAttr(): 0=無, 1=地, 2=火, 4=水, 8=風
	HP                        int32
	MaxHP                     int32
	MP                        int32
	MaxMP                     int32
	Str                       int16
	Dex                       int16
	Con                       int16
	Wis                       int16
	Intel                     int16
	Cha                       int16
	Exp                       int32                 // cumulative total exp
	BonusStats                int16                 // number of bonus stat points already allocated (level 51+)
	ElixirStats               int16                 // 萬能藥使用次數（洗點時用於計算可分配點數）
	Speed                     byte                  // 0=normal, 1=fast, etc.
	MoveSpeed                 byte                  // 0=normal, 1=hasted (green potion), 2=slowed
	BraveSpeed                byte                  // 0=none, 1=brave (attack speed), 3=elf brave
	HasteItemEquipped         int                   // Java getHasteItemEquipped(): equipped item-based haste counter
	HasteTicks                int                   // remaining ticks for haste buff (0 = expired)
	BraveTicks                int                   // remaining ticks for brave buff (0 = expired)
	WisdomTicks               int                   // remaining ticks for wisdom buff (0 = expired)
	WisdomSP                  int16                 // SP bonus from wisdom potion (removed when buff expires)
	AC                        int16                 // 真正的防禦值，越低越好；送給客戶端與計算戰鬥時用 ArmorClass
	MR                        int16                 // 裝備、魔法等加成的抗魔（S_SPMR 送的值）；判定時要加上 BaseMR
	BaseACAdj                 int16                 // 等級與基礎敏捷帶來的 AC 調整（Java resetBaseAc 的 calcAc - 10，已算進 AC）
	BaseMR                    int16                 // 職業、精神、等級/2 的基礎抗魔（Java resetBaseMr，不算進 MR）
	HitMod                    int16                 // melee hit bonus from buffs
	DmgMod                    int16                 // melee damage bonus from buffs
	BowHitMod                 int16                 // bow hit bonus from buffs
	BowDmgMod                 int16                 // bow damage bonus from buffs
	DollDmgAdd                int16                 // 魔法娃娃機率增傷量（Yiwei: dmgAdd）
	SP                        int16                 // spell power bonus from buffs
	DollDmgAddChance          int                   // 魔法娃娃機率增傷機率百分比
	HPR                       int16                 // HP regen bonus from buffs (per regen tick)
	MPR                       int16                 // MP regen bonus from buffs (per regen tick)
	FireRes                   int16                 // fire resistance
	WaterRes                  int16                 // water resistance
	WindRes                   int16                 // wind resistance
	EarthRes                  int16                 // earth resistance
	Dodge                     int16                 // dodge bonus
	RegistSustain             int16                 // 持續傷害抗性
	RegistFreeze              int16                 // 凍結抗性
	RegistStun                int16                 // 暈眩抗性
	RegistStone               int16                 // 石化抗性
	RegistBlind               int16                 // 失明抗性
	RegistSleep               int16                 // 睡眠抗性
	MagicCritical             int16                 // 魔法爆擊加成
	Initial                   charcalc.InitialStats // 創角時分配的能力，零值是沒有紀錄的舊角色
	InitBonus                 charcalc.InitialBonus // 創角能力的加成，用 SetInitial 更新
	DollDmgReduceRandomChance int                   // 魔法娃娃機率減傷機率百分比
	DollDmgReduceRandom       int16                 // 魔法娃娃機率減傷量（Yiwei: dmgDowe）
	Food                      int16                 // satiety 0-225 (225=full); sent in S_STATUS
	AccessLevel               int16                 // GM 等級（0=一般玩家, ≥200=GM）
	FoodFullTime              int64                 // 飽食度達 225 的時刻（Unix 秒）；-1=未滿（Java: _h_time，生存吶喊用）
	PKCount                   int32                 // PK kill count
	HellTime                  int32                 // 剩餘的地獄刑期（秒，Java: HellTime）
	HomeTownID                int32                 // 居住的村莊，-1 = 本月退出（Java: HomeTownID）
	Contribution              int32                 // 本月的村莊貢獻度
	TownPay                   int32                 // 還沒領的村莊福利金（Java: Pay）
	MonsKill                  int32                 // 狩獵數量（狀態視窗顯示，只放記憶體，重新登入歸零；Java: monsKill）
	HighLevel                 int16                 // 曾經達到的最高等級
	ExpRes                    int16                 // 1 = 死亡扣過經驗，可找回一次（Java: ExpRes）
	Novice                    bool                  // 目前顯示新手保護圖示（Java: STATUS_NOVICE）
	HellBound                 bool                  // 剛被判刑，等著送進地獄
	GresValid                 bool                  // 這次死亡有扣經驗，終極返生術可找回（Java: isGresValid，不存檔）
	KillCount                 int32                 // PvP 擊殺累計（排名用）
	DeathCount                int32                 // PvP 死亡累計（排名用）
	PartnerID                 int32                 // 配偶角色 ID（0=未婚；結婚系統用）
	MarriageRingID            int32                 // 結婚時使用的戒指物品 ID（Java: QUEST_MARRY step）
	TempID                    int32                 // 暫存目標 ID（Java: pc.setTempID）— 寵物改名等用途
	WarehousePassword         int32                 // 倉庫密碼（0=未設定, >0=6位數密碼）。從帳號載入。
	Chasers                   []Chaser              // 武器觸發、還沒打完的追擊

	// 武器吸血/吸魔累計值（Java: L1PcInstance dice_hp/sucking_hp/dice_mp/sucking_mp）
	DrainDiceHP       int   // 所有裝備累計的 HP 吸取機率
	DrainSuckingHP    int   // 所有裝備累計的 HP 吸取量
	DrainDiceMP       int   // 所有裝備累計的 MP 吸取機率
	DrainSuckingMP    int   // 所有裝備累計的 MP 吸取量
	WeaknessTargetID  int32 // 目前弱點曝光鎖定目標；切換目標會清除階段
	FoeSlayerBonusDmg int32 // 屠宰者額外傷害加成來源，例如娃娃效果
	WeaknessLevel     int16 // 龍騎士弱點曝光階段，0=無，1-3=階段

	// 釣魚系統
	Fishing     bool  // 是否正在釣魚
	FishX       int32 // 釣點 X 座標
	FishY       int32 // 釣點 Y 座標
	FishingTick int   // 再過幾個 tick 就有東西上鉤

	MagicHitAt time.Time // 上次被魔法打傷的時間

	LastPK    *time.Time // 上次殺害無辜玩家的時間，nil 是沒有或已經抵銷，見 Wanted
	LastElfPK *time.Time // 上次殺害同族妖精的時間，見 ElfWanted

	Karma         int32 // 善惡值（Java: L1Karma）— 正=善, 負=惡
	FightId       int32 // 0=無決鬥, >0=決鬥對手角色 ID（Java: L1PcInstance.fightId）
	PinkNameTicks int   // remaining ticks for pink name timer
	RegenHPAcc    int   // 回血累積的點數，每秒加 RegenPoints 點
	RegenMPAcc    int   // 回魔累積的點數
	RegenPace     int   // 這一秒做過最累的動作剩下的回復點數，0 = 沒有動作

	// 角色重置（洗點）暫存欄位（Java: tempMaxLevel, tempLevel, tempElixirstats 等）
	InCharReset      bool  // true=正在重置中（凍結操作）
	PinkName         bool  // temporary red name (180 seconds after attacking blue player)
	ResetTempLevel   int16 // 重置過程中的臨時等級（從 1 開始逐級升）
	ResetMaxLevel    int16 // 重置目標等級（當前等級）
	ResetElixirStats int16 // 萬能藥額外點數
	// 重置期間角色身上的能力值只供客戶端顯示，以下兩組才是依據：
	ResetStats    StatBlock             // 目前分配中的基礎值，完成時套用
	ResetOriginal ResetOriginal         // 重置前的狀態，中途斷線或存檔時寫入這組
	ResetInitial  charcalc.InitialStats // 重新分配的初始能力，完成時套用

	PendingResSkill  int32       // 待同意的復活技能 ID（61/75），0=無待復活
	PendingResCaster int32       // 施法者 CharID
	TombEffectID     int32       // 死亡時生成的墓碑 GroundEffect ID（Java: pc.get_tomb）
	PendingResGres   bool        // 待確認的復活來自終極返生術技能，可找回經驗（Java: isGres）
	Paralyzed        bool        // true when frozen/stunned/bound
	Sleeped          bool        // true when under sleep effect
	Silenced         bool        // 沉默狀態（沉默毒 / silence 技能）— 禁止施法
	AbsoluteBarrier  bool        // 絕對屏障（skill 78）— 免疫所有傷害，攻擊/施法/使用道具時解除
	ChannelsOff      ChannelsOff // 關掉的聊天頻道；客戶端登入時會重送，不用存檔
	AttackView       bool        // 浮動傷害數字開關（Java: is_attack_view，預設 true，聊天輸入 dmg 切換）
	WaterOff         bool        // GM 切換：true 時即使在 underwater 地圖也不送水的旗標給客戶端

	// ShowID 副本實例隔離標籤（對應 Java L1PcInstance.set_showId）。
	// 0 = 主世界（預設）；>=100 = 副本實例 ID（QuestWorldSystem 分配，從 100 起遞增）。
	// AOI 過濾用：相同 ShowID 才互相可見（同 mapID 多副本實例隔離）。
	// 注意 Java 用 -1 作 sentinel，Go 改用 0 因 Go 零初值=0、副本實例 ID 永遠 >= 100，0/-1 等價無歧義。

	// 火龍窟副本（MISS-P2-016）：威頓村 NPC 漢(46180) 發放「漢的袋子」(80001) 的下次可領 Unix 秒數。
	// 24 小時冷卻；0 = 從未領過。值對應 Java 角色資料的「下次任務道具可領時間」。
	NextHansBagAt int64

	// 動態 HTML 對話即時更新狀態（搭配客戶端 @dynamic patch）。
	// nil = 沒有 live dialog；非 nil = LiveDialogSystem 會定期 re-render 並重送對話。
	// 玩家任何 NPC 動作（包含關閉對話）都會清空此欄位。
	LiveDialog *LiveDialogState

	LastMoveTime int64 // time.Now().UnixNano() of last accepted move (0 = no throttle)

	AttackGate ActionGate // 攻擊頻率上限
	MoveGate   ActionGate // 移動頻率統計（只記錄，不阻擋）

	AmmoItemID  int32 // 玩家選擇的箭或飛刀，0=用背包裡的第一種
	TempCharGfx int32 // 0=use ClassID; >0=current polymorph GFX sprite
	ActiveSetID int   // armor set ID currently active (0=none); cleared when set is incomplete
	PolyID      int32 // current polymorph poly_id (for equip/skill checks; 0=not polymorphed)

	// Summon selection mode: true when "summonlist" dialog is open, waiting for player to pick a summon.
	// Set by executeSummonMonster when ring equipped; cleared by HandleNpcAction on numeric response.
	SummonSelectionMode bool
	PendingPolySkill    bool // true when skill 67 opened monlist and is waiting for player selection

	Inv          *Inventory // in-memory inventory
	Equip        Equipment  // equipped items (value type, zero-initialized = all slots empty)
	EquipBonuses EquipStats // cached equipment stat contributions (for diff on equip/unequip)

	// 額外負重加成（MISS-P1-006）— 來自魔法娃娃等系統，獨立於負重強化（技能 14）。
	// 對應 Java Doll_Weight 系列。PlayerMaxWeight 會疊加此值。
	WeightBonus int32
	// 裝備增加的負重上限百分比（Java: getWeightReduction），只套用在力量與體質算出的基礎負重。
	EquipWeightPct int16
	// 額外負重百分比（Java add_weightUP）。值 4 代表最大負重 +4%。
	WeightBonusPct int16

	// Cached current weapon visual byte (for S_PUT_OBJECT / S_CHANGE_DESC)
	CurrentWeapon byte

	// Pending teleport destination (set by teleport scroll/spell, executed by C_TELEPORT)
	HasTeleport     bool // true when a teleport is prepared and waiting for C_TELEPORT confirmation
	TeleportMapID   int16
	TeleportX       int32
	TeleportY       int32
	TeleportHeading int16
	ScrollTPMap     int16
	ScrollTPX       int32
	ScrollTPY       int32

	// 卷軸延遲傳送：特效發出後延遲 1 tick 再執行（模擬 Java Thread.sleep(196ms)）
	ScrollTPTick int // >0 = 剩餘等待 tick 數；每 tick -1，到 0 時執行傳送

	// Teleport bookmarks
	Bookmarks []Bookmark

	// Known spell IDs (skill_id values the player has learned)
	KnownSpells []int32

	// Global cast cooldown: cannot cast any spell before this time (Java: isSkillDelay)
	SkillDelayUntil time.Time

	// Active buffs: skillID → remaining ticks. Decremented each tick; removed at 0.
	ActiveBuffs map[int32]*ActiveBuff

	// Warehouse: temporary cache while warehouse UI is open
	WarehouseItems []*WarehouseCache // loaded from DB on open, nil when closed
	WarehouseType  int16             // 3=personal, 4=elf, 5=clan
	PartyLeader    bool

	// Party
	PartyID int32 // 0=not in party

	// Trade
	TradePartnerID  int32      // CharID of trade partner (0 = not trading)
	TradeWindowOpen bool       // true after target accepted trade (windows are open)
	TradeOk         bool       // true when this side has pressed confirm
	TradeGold       int32      // gold offered in trade
	TradeItems      []*InvItem // items offered in trade

	// 個人商店（擺攤）
	ShopSellList      []*PrivateShopSell // 出售清單
	ShopBuyList       []*PrivateShopBuy  // 收購清單
	ShopChat          []byte             // 商店標語（Big5 原始位元組）
	ShopPartnerCount  int                // 對方商店的商品數量快取（Java: partnersPrivateShopItemCount）
	ChatLines         int                // 洗頻檢查：從 ChatSince 起說了幾句
	ChatSince         time.Time          // 洗頻檢查：第一句的時間
	NoAskMassTeleport bool               // true=關閉集體傳送詢問；false=Java 預設會詢問
	PrivateShop       bool               // true = 正在擺攤中
	ShopTradingLocked bool               // true = 有人正在購買中，防止併發

	// 光源（Java turnOnOffLight: 0=無光, 14=日光術, 最大值=角色周圍亮光圈半徑）
	LightSize byte

	// --- 中毒系統（Java L1Poison）---
	// PoisonType: 0=無, 1=傷害毒, 2=沉默毒, 3=麻痺毒延遲中, 4=麻痺毒已麻痺
	PoisonType byte
	// --- 詛咒麻痺系統（Java L1CurseParalysis，與毒系統獨立）---
	// CurseType: 0=無, 1=詛咒延遲中, 2=詛咒已麻痺
	CurseType              byte
	PoisonDmgAmount        int16  // 傷害毒每次扣血量（NPC攻擊:20, 毒咒:5）
	PoisonTicksLeft        int    // 毒剩餘 ticks（傷害毒:150, 麻痺延遲:100, 麻痺:80）
	PoisonDmgTimer         int    // 傷害毒：距下次扣血的 tick 計數（每 15 tick 扣一次）
	PoisonDmgIntervalTicks int    // 傷害毒扣血間隔；0 表示使用 Java 一般預設 15 ticks
	PoisonParalysisTicks   int    // 麻痺毒延遲後的麻痺持續 ticks；0 表示使用 Java 一般預設 80 ticks
	PoisonAttacker         uint64 // 施毒者 SessionID（傷害毒歸屬用）

	CurseTicksLeft int // 詛咒剩餘 ticks（延遲:25, 麻痺:20）

	// AOI 可見性追蹤（VisibilitySystem 使用）

	// .tospawn 找到的重生點與目前停在第幾個，不存檔
	SpawnTour      []data.SpawnEntry
	SpawnTourIndex int

	// Pending yes/no dialog (S_Message_YN response tracking)
	PendingYesNoType int16 // 0=none, 252=trade confirm, 953=party invite, etc.
	// Party invite context: what type of party the inviter wants to create
	// Java: pc.setPartyType(type) — 0=normal, 1=auto-share
	PartyInviteType  byte
	PendingYesNoData int32 // related charID (trade partner or party inviter)

	// Party position refresh: Java L1PartyRefresh runs every 25 seconds.
	// Counter decrements each tick; at 0, sends position refresh and resets.
	PartyRefreshTicks int

	// Crafting: set when S_InputAmount is sent, cleared on C_Amount response.
	// Non-empty value means the next opcode 11 (C_HYPERTEXT_INPUT_RESULT) should be
	// interpreted as C_Amount (crafting batch response) instead of monlist (polymorph).
	PendingCraftAction string

	// 火神工匠系統：玩家選擇配方後，儲存當前選中的配方 action key 和 NPC 物件 ID。
	// "confirm craft" 時用這些資訊找到對應配方。
	PendingCraftKey   string // 當前選中的配方 action key（如 "A", "B"... "a1"...）
	PendingCraftIndex int    // ItemBlend 配方瀏覽的目前索引（cancel craft 循環用）

	// 交易視窗延遲發送：S_Trade 先開視窗，延遲 1 tick 再發 S_TradeAddItem。
	// 3.80C 客戶端在同一 tick 收到 S_Trade + S_TradeAddItem 時，交易視窗尚未初始化完成，
	// 導致物品不顯示。正常交易中物品是玩家手動拖入的，自然有延遲。
	CraftTradeTick    int   // >0 = 剩餘等待 tick 數；每 tick -1，到 0 時發送交易物品
	PendingCraftNpcID int32 // 當前互動的 NPC ID（非物件 ID）

	// 火神精煉：當玩家開啟精煉介面時，記住 NPC 物件 ID，以便 C_Result 攔截。
	// 0 = 未開啟精煉介面。
	FireSmithNpcObjID     int32
	PendingAuctionHouseID int32 // 拍賣出價待處理的小屋 ID（0=無）

	// 出售小屋：S_SellHouse 發送後的待處理狀態（Java agsell 流程）
	PendingSellHouseID int32 // 售屋等待 C_Amount 回覆的小屋 ID（0=無）

	// 旅館租房：記錄 S_HowManyKey 發送後的待處理狀態
	PendingInnNpcObjID int32 // 旅館 NPC 物件 ID（0=無待處理）
	PendingInnRoomNum  int32 // 選中的房間號碼
	PendingInnHall     bool  // 是否租會議室
	// GM 的顯示開關（.findinvis、.hpbar、.showtrap），由 VisibilitySystem 套用到畫面，不存檔
	FindInvis    bool  // 看得到隱身的玩家
	HPBars       bool  // 顯示附近怪物與玩家的血條
	ShowTraps    bool  // 顯示陷阱
	TeleNpcObjID int32 // NPC object ID for the teleport dialog

	// Paginated teleport (Npc_Teleport): current browsing state
	TelePage     int    // current page (0-based)
	TeleCategory string // current category key (e.g., "A", "B", "H01")

	// Buddy/friend list (persisted to DB, loaded on enter world)
	Buddies []BuddyEntry

	// Exclude/block list (session-only, max 16 entries, NOT persisted)
	ExcludeList []string

	// 任務進度（登入時從 character_quests 載入）
	// key=quest_id, value=step（0=未開始, 1~254=進行中, 255=已完成）
	Quests map[int32]int32

	// 物品使用延遲（runtime-only，不持久化）
	// key=DelayID (如 502=道具共用), value=到期時間
	ItemDelays map[int]time.Time

	// 限時地圖定時器（Java: MapTimerThread / character_maps_time）
	MapTimeUsed       map[int]int // key=組別 OrderID, value=已使用秒數
	MapTimerGroupIdx  int         // 當前所在限時地圖組 OrderID（-1 或 0 = 不在限時地圖）
	MapTimerRemaining int         // 剩餘秒數（runtime 快取）
	MapTimerTickAcc   int         // tick 累加器（每 5 tick = 1 秒）

	// VIP 物品系統：已啟用的 VIP 物品 objectID，按 type 分組（同 type 只能一個）。
	// key=VIP type, value=InvItem.ObjectID
	ActiveVIP map[int]int32 // VIP 類型 → 生效中的道具 ID
	// VIPBonus 是 VIP 已加到角色身上的能力值與 HP/MP 上限，存檔時要扣掉
	VIPBonus StatBlock

	// Dirty flag for batch persistence. Set to true when any persisted state
	// changes (position, HP/MP, exp, inventory, buffs). PersistenceSystem only
	// saves dirty players and resets this flag after each successful save.
	Dirty bool

	// SavedInventory 是最後一次自動存檔時的背包摘要，不同就代表需要再存。
	SavedInventory uint64

	heard uint64 // 拿到第幾個動作了，見 State.Echo
	slot  int    // 在 State.roster 的第幾個
}

// BuddyEntry represents a single buddy in the player's friend list.
type BuddyEntry struct {
	CharID int32
	Name   string
}

// WarehouseCache maps a temporary objectID to a DB warehouse item.
type WarehouseCache struct {
	TempObjID        int32
	DbID             int32 // warehouse_items.id in DB
	ItemID           int32
	Count            int32
	EnchantLvl       int16
	Bless            int16
	Stackable        bool
	Identified       bool
	UseType          byte // 0=etcitem, 1=weapon, 2=armor
	LastUsedAt       int64
	ChargeCount      int16
	Durability       int8
	AttrEnchantKind  int8
	AttrEnchantLevel int8
	InnHall          bool
	InnDueTime       int64
	Acc              AccessoryBonus
	InnKeyID         int32
	InnNpcID         int32
	RemainTime       int32
	Name             string
	InvGfx           int32
	Weight           int32
}

// PrivateShopSell 個人商店出售清單項目。
type PrivateShopSell struct {
	ItemObjectID int32 // 出售物品的 ObjectID
	SellTotal    int32 // 預計出售的總數量
	SellPrice    int32 // 單價
	SoldCount    int32 // 已出售的累計數量
}

// PrivateShopBuy 個人商店收購清單項目。
type PrivateShopBuy struct {
	ItemObjectID int32 // 背包中作為「樣本」的物品 ObjectID
	ItemID       int32 // 物品模板 ID（驗證用）
	EnchantLvl   int8  // 要求的強化等級
	BuyTotal     int32 // 預計收購的總數量
	BuyPrice     int32 // 收購單價
	BoughtCount  int32 // 已收購的累計數量
}

// ActiveBuff tracks a single active buff/debuff on a player.
type ActiveBuff struct {
	TicksLeft int // remaining ticks (0 = permanent until cancelled)
	SkillID   int32
	// Stat deltas applied when buff started (reversed on removal)
	DeltaAC            int16
	DeltaStr           int16
	DeltaDex           int16
	DeltaCon           int16
	DeltaWis           int16
	DeltaIntel         int16
	DeltaCha           int16
	DeltaMaxHP         int32
	DeltaMaxMP         int32
	DeltaHitMod        int16
	DeltaDmgMod        int16
	DeltaSP            int16
	DeltaMR            int16
	DeltaHPR           int16
	DeltaMPR           int16
	DeltaBowHit        int16
	DeltaBowDmg        int16
	DeltaWeightPct     int16
	DeltaFireRes       int16
	DeltaWaterRes      int16
	DeltaWindRes       int16
	DeltaEarthRes      int16
	DeltaDodge         int16
	DeltaRegistSustain int16
	DeltaRegistFreeze  int16
	DeltaRegistStun    int16
	DeltaRegistStone   int16
	DeltaRegistBlind   int16
	DeltaRegistSleep   int16
	DeltaMagicCritical int16
	// Special flags for non-stat effects
	SetMoveSpeed       byte // if > 0, the buff set MoveSpeed to this value
	SetBraveSpeed      byte // if > 0, the buff set BraveSpeed to this value
	SetInvisible       bool // buff made player invisible
	SetParalyzed       bool // buff paralyzed/froze player
	SetSleeped         bool // buff put player to sleep
	SetSilenced        bool // buff made player unable to cast spells
	SetAbsoluteBarrier bool // buff 設定了絕對屏障（到期/移除時清 flag）
}

// ArmorClass 是有效的防禦值，限制在 -128～127（l1j-tw L1Character.setAc）。客戶端用一個位元組顯示，
// 再低就會變成正的。AC 保留真正的數值，脫下裝備時才減得回來。
func (p *PlayerInfo) ArmorClass() int { return min(max(int(p.AC), math.MinInt8), math.MaxInt8) }

// HasBuff returns true if the player has the given skill effect active.
func (p *PlayerInfo) HasBuff(skillID int32) bool {
	if p.ActiveBuffs == nil {
		return false
	}
	_, ok := p.ActiveBuffs[skillID]
	return ok
}

// GetBuff returns the active buff for a skillID, or nil if not found.
func (p *PlayerInfo) GetBuff(skillID int32) *ActiveBuff {
	if p.ActiveBuffs == nil {
		return nil
	}
	return p.ActiveBuffs[skillID]
}

// AddBuff adds or replaces a buff. Returns the old buff if replaced, for stat reversal.
func (p *PlayerInfo) AddBuff(buff *ActiveBuff) *ActiveBuff {
	if p.ActiveBuffs == nil {
		p.ActiveBuffs = make(map[int32]*ActiveBuff)
	}
	old := p.ActiveBuffs[buff.SkillID]
	p.ActiveBuffs[buff.SkillID] = buff
	return old
}

// RemoveBuff removes a buff and returns it for stat reversal, or nil if not found.
func (p *PlayerInfo) RemoveBuff(skillID int32) *ActiveBuff {
	if p.ActiveBuffs == nil {
		return nil
	}
	old := p.ActiveBuffs[skillID]
	delete(p.ActiveBuffs, skillID)
	return old
}

// IsQuestDone 檢查指定任務是否已完成（step == 255）。
func (p *PlayerInfo) IsQuestDone(questID int32) bool {
	return p.Quests[questID] == 255
}

// QuestStep 取得指定任務的進度步驟（0=未開始）。
func (p *PlayerInfo) QuestStep(questID int32) int32 {
	return p.Quests[questID]
}

// SetQuestStep 設定任務進度步驟。
func (p *PlayerInfo) SetQuestStep(questID, step int32) {
	if p.Quests == nil {
		p.Quests = make(map[int32]int32)
	}
	if step == 0 {
		delete(p.Quests, questID)
	} else {
		p.Quests[questID] = step
	}
}

// KnownPos 是第一次看到時的位置。
type KnownPos struct{ X, Y int32 }

// KnownEntities 追蹤玩家目前視野中的已知實體（類似 Java knownObjects）。
// VisibilitySystem 每 2 tick 掃描一次，與此集合做 diff。
type KnownEntities struct {
	Players       map[int32]KnownPos // CharID → 位置
	Npcs          map[int32]KnownPos // NPC 實例 ID → 位置
	Summons       map[int32]KnownPos // 召喚獸 ID → 位置
	Dolls         map[int32]KnownPos // 魔法娃娃 ID → 位置
	Hierarchs     map[int32]KnownPos // 隨身祭司 ID → 位置
	Followers     map[int32]KnownPos // 隨從 ID → 位置
	Pets          map[int32]KnownPos // 寵物 ID → 位置
	GroundItems   map[int32]KnownPos // 地面物品 ID → 位置
	GroundEffects map[int32]KnownPos // 地面技能效果 ID → 位置
	Doors         map[int32]KnownPos // 門 ID → 位置
	Traps         map[int32]KnownPos // 陷阱 ID → 位置（GM 開了 .showtrap 才有）
	HPBars        map[int32]int16    // 物件 ID → 畫面上的血量百分比（GM 開了 .hpbar 才有）

	// LastPlayers 是上一次更新畫面時看到的玩家，順序和當時找到的一樣。
	// VisibilitySystem 拿來省掉逐一查 Players；個數和 Players 不同時代表別的地方改過，不能用。
	LastPlayers []*PlayerInfo
}

// NewKnownEntities 建立空白的已知實體集合。
func NewKnownEntities() *KnownEntities {
	return &KnownEntities{
		Players:       make(map[int32]KnownPos),
		Npcs:          make(map[int32]KnownPos),
		Summons:       make(map[int32]KnownPos),
		Dolls:         make(map[int32]KnownPos),
		Hierarchs:     make(map[int32]KnownPos),
		Followers:     make(map[int32]KnownPos),
		Pets:          make(map[int32]KnownPos),
		GroundItems:   make(map[int32]KnownPos),
		GroundEffects: make(map[int32]KnownPos),
		Doors:         make(map[int32]KnownPos),
		Traps:         make(map[int32]KnownPos),
		HPBars:        make(map[int32]int16),
	}
}

// Reset 清空所有已知實體（用於傳送、rejectMove 等場景）。
func (k *KnownEntities) Reset() {
	clear(k.Players)
	clear(k.Npcs)
	clear(k.Summons)
	clear(k.Dolls)
	clear(k.Hierarchs)
	clear(k.Followers)
	clear(k.Pets)
	clear(k.GroundItems)
	clear(k.GroundEffects)
	clear(k.Doors)
	clear(k.Traps)
	clear(k.HPBars)
	clear(k.LastPlayers)
	k.LastPlayers = k.LastPlayers[:0]
}

// Bookmark is a saved teleport location for a player.
type Bookmark struct {
	Name  string // display name
	ID    int32  // unique bookmark ID (auto-increment from DB)
	X     int32
	Y     int32
	MapID int16
}

// EntityGrid 記錄哪一格站著誰，查一格只要查一次表。同一格可以有好幾個（怪物卡住時會互相穿過）。
// 玩家編號小於 100,000，NPC 從 200,000,000 開始，不會重複。
type EntityGrid struct {
	tiles map[uint64]int32   // 最先站上去的；一格幾乎都只有一個，不用替每一格另外配置清單
	more  map[uint64][]int32 // 同一格的其他人
}

func newEntityGrid() *EntityGrid {
	return &EntityGrid{tiles: map[uint64]int32{}, more: map[uint64][]int32{}}
}

// Occupy 讓 id 站在這一格。
func (g *EntityGrid) Occupy(mapID int16, x, y int32, id int32) {
	k := spot(mapID, x, y)
	first, taken := g.tiles[k]
	switch {
	case !taken:
		g.tiles[k] = id
	case first != id && !slices.Contains(g.more[k], id):
		g.more[k] = append(g.more[k], id)
	}
}

// Vacate 讓 id 離開這一格；不在這一格就不做事。
func (g *EntityGrid) Vacate(mapID int16, x, y int32, id int32) {
	k := spot(mapID, x, y)
	first, taken := g.tiles[k]
	if !taken {
		return
	}
	rest := g.more[k]
	switch {
	case first != id:
		rest = slices.DeleteFunc(rest, func(other int32) bool { return other == id })
	case len(rest) > 0:
		g.tiles[k], rest = rest[0], rest[1:]
	default:
		delete(g.tiles, k)
		return
	}
	if len(rest) > 0 {
		g.more[k] = rest
	} else {
		delete(g.more, k)
	}
}

// Move 讓 id 從一格走到另一格。
func (g *EntityGrid) Move(mapID int16, oldX, oldY, newX, newY int32, id int32) {
	if oldX == newX && oldY == newY {
		return
	}
	g.Vacate(mapID, oldX, oldY, id)
	g.Occupy(mapID, newX, newY, id)
}

// IsOccupied 回報這一格有沒有 exclude 以外的人。
func (g *EntityGrid) IsOccupied(mapID int16, x, y int32, exclude int32) bool {
	k := spot(mapID, x, y)
	first, taken := g.tiles[k]
	return taken && (first != exclude || len(g.more[k]) > 0)
}

// OccupantAt 回傳最先站在這一格的，沒有人時是 0。
func (g *EntityGrid) OccupantAt(mapID int16, x, y int32) int32 {
	return g.tiles[spot(mapID, x, y)]
}

// State tracks all players and NPCs currently in-world.
// Single-goroutine access only (game loop).
type State struct {
	Kills int // 打倒的怪物數，TakeKills 時歸零

	bySession map[uint64]*PlayerInfo // SessionID → PlayerInfo
	byCharID  map[int32]*PlayerInfo  // CharID → PlayerInfo
	byName    map[string]*PlayerInfo // CharName → PlayerInfo
	aoi       *AOIGrid[*PlayerInfo]
	roster    []*PlayerInfo   // 所有玩家；分給幾個核心一起做時用
	npcAoi    *AOIGrid[int32] // NPC、召喚獸、娃娃、祭司、隨從與寵物
	effectAoi *AOIGrid[int32]
	groundAoi *AOIGrid[*GroundItem]
	entity    *EntityGrid

	npcs    map[int32]*NpcInfo // NPC object ID → NpcInfo
	npcList []*NpcInfo         // all NPCs (for tick iteration)

	doors    map[int32]*DoorInfo // door object ID → DoorInfo
	doorList []*DoorInfo         // all doors (for tick iteration)
	doorAoi  *AOIGrid[int32]     // 門的空間格網（門不會移動，只在新增／移除時更新）
	doorBuf  []int32

	pets      map[int32]*PetInfo      // pet object ID → PetInfo
	summons   map[int32]*SummonInfo   // summon object ID → SummonInfo
	dolls     map[int32]*DollInfo     // doll object ID → DollInfo
	followers map[int32]*FollowerInfo // follower object ID → FollowerInfo
	hierarchs map[int32]*HierarchInfo // hierarch object ID → HierarchInfo

	groundItems   map[int32]*GroundItem   // ground item object ID → GroundItem
	groundEffects map[int32]*GroundEffect // ground skill effect object ID → GroundEffect
	furnitureNpcs map[int32]int32         // 道具 objectID → NPC objectID

	Parties      *PartyManager
	ChatParties  *ChatPartyManager
	Clans        *ClanManager
	WorldChatOff bool // GM 關閉全體聊天（世界與交易頻道）

	// Weather & game time (accessed from game loop only)
	Weather byte // current weather type (0=clear, 1-3=snow, 17-19=rain)

	// 可重用 AOI 查詢 buffer（遊戲迴圈單線程，無需鎖）
	aoiBuf []*PlayerInfo
	late   []net.Late
	lates  [parallel.MaxWorkers][]net.Late // DeliverEchoes 每個 worker 各一份

	echoed uint64               // 記到第幾個動作，見 Echo
	noisy  []*cell[*PlayerInfo] // 有動作還沒分給大家的格子

	npcAoiBuf    []int32
	effectAoiBuf []int32
}

// RandomizeWeather picks a random weather with weighted distribution.
// Java defaults weather to 4 (clear) and never auto-changes. In Go, we add
// some variety but keep clear weather dominant (~60%) to avoid constant rain/snow.
// Valid values: 0=clear, 1-3=snow, 17-19=rain (Java confirms 17-19, not 16).
func (s *State) RandomizeWeather() {
	roll := rand.Intn(10) // 0-9
	switch {
	case roll < 6: // 60% clear
		s.Weather = 0
	case roll < 8: // 20% snow (light)
		s.Weather = byte(1 + rand.Intn(3)) // 1, 2, or 3
	default: // 20% rain (light)
		s.Weather = byte(17 + rand.Intn(3)) // 17, 18, or 19
	}
}

func NewState() *State {
	return &State{
		bySession:     make(map[uint64]*PlayerInfo),
		byCharID:      make(map[int32]*PlayerInfo),
		byName:        make(map[string]*PlayerInfo),
		aoi:           NewAOIGrid[*PlayerInfo](),
		npcAoi:        NewAOIGrid[int32](),
		effectAoi:     NewAOIGrid[int32](),
		groundAoi:     NewAOIGrid[*GroundItem](),
		entity:        newEntityGrid(),
		Parties:       NewPartyManager(),
		ChatParties:   NewChatPartyManager(),
		Clans:         NewClanManager(),
		npcs:          make(map[int32]*NpcInfo),
		doors:         make(map[int32]*DoorInfo),
		doorAoi:       NewAOIGrid[int32](),
		pets:          make(map[int32]*PetInfo),
		summons:       make(map[int32]*SummonInfo),
		dolls:         make(map[int32]*DollInfo),
		followers:     make(map[int32]*FollowerInfo),
		groundItems:   make(map[int32]*GroundItem),
		groundEffects: make(map[int32]*GroundEffect),
		furnitureNpcs: make(map[int32]int32),
	}
}

// AddPlayer registers a player in the world.
func (s *State) AddPlayer(p *PlayerInfo) {
	if old := s.bySession[p.SessionID]; old != nil && old != p {
		s.dismiss(old)
		s.aoi.Remove(old)
	}
	s.dismiss(p) // 已經在世界裡的重新登記
	s.bySession[p.SessionID] = p
	s.byCharID[p.CharID] = p
	s.byName[p.Name] = p
	s.aoi.Put(p, p.X, p.Y, p.MapID)
	s.entity.Occupy(p.MapID, p.X, p.Y, p.CharID)
	s.enroll(p)
}

// RemovePlayer removes a player from the world.
func (s *State) RemovePlayer(sessionID uint64) *PlayerInfo {
	p, ok := s.bySession[sessionID]
	if !ok {
		return nil
	}
	s.dismiss(p)
	s.aoi.Remove(p)
	s.entity.Vacate(p.MapID, p.X, p.Y, p.CharID)
	delete(s.bySession, sessionID)
	delete(s.byCharID, p.CharID)
	delete(s.byName, p.Name)
	// 離線的人身上記著看到過的人，那些人又記著別人：只要還有一個地方留著其中一個，整串連同各自的連線都不能回收。
	if p.Known != nil {
		p.Known.LastPlayers = nil
	}
	clear(s.aoiBuf[:cap(s.aoiBuf)])
	return p
}

// GetBySession returns a player by session ID.
func (s *State) GetBySession(sessionID uint64) *PlayerInfo {
	return s.bySession[sessionID]
}

// GetByCharID returns a player by character DB ID.
func (s *State) GetByCharID(charID int32) *PlayerInfo {
	return s.byCharID[charID]
}

// GetByName returns a player by character name.
func (s *State) GetByName(name string) *PlayerInfo {
	return s.byName[name]
}

// UpdatePosition moves a player and updates AOI grid + entity grid.
func (s *State) UpdatePosition(sessionID uint64, newX, newY int32, newMapID int16, heading int16) {
	p := s.bySession[sessionID]
	if p == nil {
		return
	}
	s.catchUp(p)
	oldX, oldY, oldMap := p.X, p.Y, p.MapID
	p.X = newX
	p.Y = newY
	p.MapID = newMapID
	p.Heading = heading
	s.aoi.Put(p, newX, newY, newMapID)
	if newMapID == oldMap {
		s.entity.Move(oldMap, oldX, oldY, newX, newY, p.CharID)
	} else {
		s.entity.Vacate(oldMap, oldX, oldY, p.CharID)
		s.entity.Occupy(newMapID, newX, newY, p.CharID)
	}
}

// GetNearbyPlayers 回傳畫面內的玩家，不管在哪個副本（Java: PC_RECOGNIZE_RANGE 20 格）。
func (s *State) GetNearbyPlayers(x, y int32, mapID int16, excludeSession uint64) []*PlayerInfo {
	cells, n := s.aoi.around(x, y, mapID)
	if n == 0 {
		return nil
	}
	result := make([]*PlayerInfo, 0, n)
	for _, c := range cells {
		if c == nil {
			continue
		}
		for _, p := range c.items {
			if p.SessionID != excludeSession && inView(p.X, p.Y, x, y) {
				result = append(result, p)
			}
		}
	}
	return result
}

// GetNearbyPlayersInShow 同 GetNearbyPlayers，但額外用 ShowID 過濾。
// 用於副本系統（MISS-P0-003）：相同 ShowID 才互相可見。
// viewerShowID=0 代表主世界視角，只看得到 ShowID=0 的玩家；副本內視角同理只看自己副本。
func (s *State) GetNearbyPlayersInShow(x, y int32, mapID int16, excludeSession uint64, viewerShowID int32) []*PlayerInfo {
	var result []*PlayerInfo
	s.EachNearbyInShow(x, y, mapID, excludeSession, viewerShowID, func(p *PlayerInfo) {
		if result == nil {
			_, n := s.aoi.around(x, y, mapID)
			result = make([]*PlayerInfo, 0, n)
		}
		result = append(result, p)
	})
	return result
}

// EachNearbyInShow 對畫面內每一個同副本的玩家呼叫 fn，不用另外配置名單；fn 裡不可以讓玩家移動或離開。
func (s *State) EachNearbyInShow(x, y int32, mapID int16, exclude uint64, showID int32, fn func(*PlayerInfo)) {
	cells, _ := s.aoi.around(x, y, mapID)
	for _, c := range cells {
		if c == nil {
			continue
		}
		for _, p := range c.items {
			if p.SessionID != exclude && p.ShowID == showID && inView(p.X, p.Y, x, y) {
				fn(p)
			}
		}
	}
}

// GetNearbyPlayersInShowRange 同 GetNearbyPlayersInShow，但使用指定 Chebyshev 半徑。
func (s *State) GetNearbyPlayersInShowRange(x, y int32, mapID int16, excludeSession uint64, viewerShowID int32, radius int32) []*PlayerInfo {
	radius = max(radius, 0)
	s.aoiBuf = s.aoi.AppendNear(s.aoiBuf[:0], x, y, mapID, radius)
	if len(s.aoiBuf) == 0 {
		return nil
	}
	result := make([]*PlayerInfo, 0, len(s.aoiBuf))
	for _, p := range s.aoiBuf {
		if p.SessionID == excludeSession {
			continue
		}
		if p.ShowID != viewerShowID {
			continue
		}
		dx := p.X - x
		dy := p.Y - y
		if dx < 0 {
			dx = -dx
		}
		if dy < 0 {
			dy = -dy
		}
		dist := dx
		if dy > dist {
			dist = dy
		}
		if dist <= radius {
			result = append(result, p)
		}
	}
	return result
}

// ChangePlayerHeading 更新玩家朝向。
func (s *State) ChangePlayerHeading(player *PlayerInfo, heading int16) {
	player.Heading = heading
}

// PlayerCount returns the number of players in-world.
func (s *State) PlayerCount() int {
	return len(s.bySession)
}

// Watched 回報有沒有玩家在畫面上看得到這個座標；怪物要等沒有人看著才會在這裡出現（Java: L1World.getVisiblePlayer）。
func (s *State) Watched(x, y int32, mapID int16) bool {
	cells, _ := s.aoi.around(x, y, mapID)
	return slices.ContainsFunc(cells, func(c *cell[*PlayerInfo]) bool {
		return c != nil && slices.ContainsFunc(c.items, func(p *PlayerInfo) bool { return onScreen(x, y, p.X, p.Y) })
	})
}

// NobodyAround 回報這個座標周圍 3×3 格都沒有玩家，畫面內一定沒有人；回傳 false 時不一定有人。
func (s *State) NobodyAround(x, y int32, mapID int16) bool {
	_, n := s.aoi.around(x, y, mapID)
	return n == 0
}

// TakeKills 回傳上次呼叫到現在打倒了幾隻怪物。
func (s *State) TakeKills() int {
	n := s.Kills
	s.Kills = 0
	return n
}

// AllPlayers iterates all in-world players.
// 走名單不走 map：好幾個系統每圈都要看過每一個人，一萬人時光是走 map 就佔主迴圈近一成。
// 由後往前，fn 可以讓目前這個人離開世界，補進他位子的是已經看過的人；不可以移走別人。
func (s *State) AllPlayers(fn func(*PlayerInfo)) {
	for i := len(s.roster) - 1; i >= 0; i-- {
		fn(s.roster[i])
	}
}

// --- Door methods ---

// AddDoor registers a door in the world.
func (s *State) AddDoor(door *DoorInfo) {
	if old := s.doors[door.ID]; old != nil {
		s.RemoveDoor(old.ID)
	}
	s.doors[door.ID] = door
	s.doorList = append(s.doorList, door)
	s.doorAoi.Put(door.ID, door.X, door.Y, door.MapID)
}

// GetDoor returns a door by its object ID.
func (s *State) GetDoor(id int32) *DoorInfo {
	return s.doors[id]
}

// GetNearbyDoors returns all doors visible from the given position (Chebyshev <= 20).
func (s *State) GetNearbyDoors(x, y int32, mapID int16) []*DoorInfo {
	if len(s.doors) == 0 {
		return nil
	}
	var result []*DoorInfo
	s.doorBuf = s.doorAoi.AppendNear(s.doorBuf[:0], x, y, mapID, ViewRange)
	for _, id := range s.doorBuf {
		door := s.doors[id]
		if door == nil || door.MapID != mapID {
			continue
		}
		dx := door.X - x
		dy := door.Y - y
		if dx < 0 {
			dx = -dx
		}
		if dy < 0 {
			dy = -dy
		}
		dist := dx
		if dy > dist {
			dist = dy
		}
		if dist <= 20 {
			result = append(result, door)
		}
	}
	return result
}

// GetDoorsByMap 回傳指定地圖上的所有門。
func (s *State) GetDoorsByMap(mapID int16) []*DoorInfo {
	var result []*DoorInfo
	for _, door := range s.doorList {
		if door.MapID == mapID {
			result = append(result, door)
		}
	}
	return result
}

// TickDoors 倒數會自動關上的門，回傳這一 tick 剛關上的。
func (s *State) TickDoors() (closed []*DoorInfo) {
	for _, door := range s.doorList {
		if door.closeIn == 0 {
			continue
		}
		if door.closeIn--; door.closeIn == 0 && door.Close() {
			closed = append(closed, door)
		}
	}
	return closed
}

// RemoveDoor removes a door by its object ID.
func (s *State) RemoveDoor(id int32) {
	if _, ok := s.doors[id]; !ok {
		return
	}
	s.doorAoi.Remove(id)
	delete(s.doors, id)
	for i, d := range s.doorList {
		if d.ID == id {
			s.doorList = append(s.doorList[:i], s.doorList[i+1:]...)
			break
		}
	}
}

// DoorCount returns total door count.
func (s *State) DoorCount() int {
	return len(s.doors)
}

// GetNearbyPets returns all alive pets visible from the given position (Chebyshev <= 20).
func (s *State) GetNearbyPets(x, y int32, mapID int16) []*PetInfo {
	if len(s.pets) == 0 {
		return nil
	}
	s.npcAoiBuf = s.npcAoi.AppendNear(s.npcAoiBuf[:0], x, y, mapID, ViewRange)
	nearbyIDs := s.npcAoiBuf
	var result []*PetInfo
	for _, nid := range nearbyIDs {
		pet := s.pets[nid]
		if pet == nil || pet.Dead {
			continue
		}
		dx := pet.X - x
		dy := pet.Y - y
		if dx < 0 {
			dx = -dx
		}
		if dy < 0 {
			dy = -dy
		}
		dist := dx
		if dy > dist {
			dist = dy
		}
		if dist <= 20 {
			result = append(result, pet)
		}
	}
	return result
}

func (s *State) GetNearbyPetsInShow(x, y int32, mapID int16, showID int32) []*PetInfo {
	if len(s.pets) == 0 {
		return nil
	}
	s.npcAoiBuf = s.npcAoi.AppendNear(s.npcAoiBuf[:0], x, y, mapID, ViewRange)
	nearbyIDs := s.npcAoiBuf
	var result []*PetInfo
	for _, nid := range nearbyIDs {
		pet := s.pets[nid]
		if pet == nil || pet.Dead || pet.ShowID != showID {
			continue
		}
		dx := pet.X - x
		dy := pet.Y - y
		if dx < 0 {
			dx = -dx
		}
		if dy < 0 {
			dy = -dy
		}
		dist := dx
		if dy > dist {
			dist = dy
		}
		if dist <= 20 {
			result = append(result, pet)
		}
	}
	return result
}

// --- Ground item methods ---

// AddGroundItem registers a ground item in the world.
func (s *State) AddGroundItem(item *GroundItem) {
	s.groundItems[item.ID] = item
	s.groundAoi.Put(item, item.X, item.Y, item.MapID)
}

// RemoveGroundItem removes a ground item from the world.
func (s *State) RemoveGroundItem(id int32) *GroundItem {
	item, ok := s.groundItems[id]
	if !ok {
		return nil
	}
	delete(s.groundItems, id)
	s.groundAoi.Remove(item)
	return item
}

// ClearGroundItems 移除地圖上所有地面物品，不通知客戶端。
func (s *State) ClearGroundItems(mapID int16) {
	s.SweepGroundItems(func(item *GroundItem) bool { return item.MapID == mapID })
}

// GetGroundItem returns a ground item by its object ID.
func (s *State) GetGroundItem(id int32) *GroundItem {
	return s.groundItems[id]
}

// SweepGroundItems 移除 remove 回傳 true 的地面物品並回傳它們，不通知客戶端。
func (s *State) SweepGroundItems(remove func(*GroundItem) bool) []*GroundItem {
	var swept []*GroundItem
	maps.DeleteFunc(s.groundItems, func(_ int32, item *GroundItem) bool {
		if !remove(item) {
			return false
		}
		s.groundAoi.Remove(item)
		swept = append(swept, item)
		return true
	})
	return swept
}

// GetNearbyGroundItems returns all ground items visible from the given position (Chebyshev <= 20).
func (s *State) GetNearbyGroundItems(x, y int32, mapID int16) []*GroundItem {
	var result []*GroundItem
	for _, item := range s.groundAoi.AppendNear(nil, x, y, mapID, ViewRange) {
		dx := item.X - x
		dy := item.Y - y
		if dx < 0 {
			dx = -dx
		}
		if dy < 0 {
			dy = -dy
		}
		dist := dx
		if dy > dist {
			dist = dy
		}
		if dist <= 20 {
			result = append(result, item)
		}
	}
	return result
}

func (s *State) GetNearbyGroundItemsInShow(x, y int32, mapID int16, viewerShowID int32) []*GroundItem {
	var result []*GroundItem
	for _, item := range s.groundAoi.AppendNear(nil, x, y, mapID, ViewRange) {
		if item.ShowID != viewerShowID {
			continue
		}
		dx := item.X - x
		dy := item.Y - y
		if dx < 0 {
			dx = -dx
		}
		if dy < 0 {
			dy = -dy
		}
		dist := dx
		if dy > dist {
			dist = dy
		}
		if dist <= 20 {
			result = append(result, item)
		}
	}
	return result
}

// TickGroundItems decrements TTL on ground items and returns expired ones.
func (s *State) TickGroundItems() []*GroundItem {
	var expired []*GroundItem
	for id, item := range s.groundItems {
		if item.NoExpire {
			continue
		}
		if item.TTL > 0 {
			item.TTL--
			if item.TTL <= 0 {
				expired = append(expired, item)
				delete(s.groundItems, id)
				s.groundAoi.Remove(item)
			}
		}
	}
	return expired
}

// --- Ground effect methods ---

func (s *State) AddGroundEffect(effect *GroundEffect) {
	s.groundEffects[effect.ID] = effect
	s.effectAoi.Put(effect.ID, effect.X, effect.Y, effect.MapID)
}

func (s *State) RemoveGroundEffect(id int32) *GroundEffect {
	effect, ok := s.groundEffects[id]
	if !ok {
		return nil
	}
	s.effectAoi.Remove(effect.ID)
	delete(s.groundEffects, id)
	return effect
}

func (s *State) GetGroundEffect(id int32) *GroundEffect {
	return s.groundEffects[id]
}

func (s *State) GroundEffectList() []*GroundEffect {
	result := make([]*GroundEffect, 0, len(s.groundEffects))
	for _, effect := range s.groundEffects {
		result = append(result, effect)
	}
	return result
}

func (s *State) GetNearbyGroundEffects(x, y int32, mapID int16) []*GroundEffect {
	s.effectAoiBuf = s.effectAoi.AppendNear(s.effectAoiBuf[:0], x, y, mapID, ViewRange)
	nearbyIDs := s.effectAoiBuf
	result := make([]*GroundEffect, 0, len(nearbyIDs))
	for _, id := range nearbyIDs {
		effect := s.groundEffects[id]
		if effect == nil || effect.MapID != mapID {
			continue
		}
		if chebyshevDistance32(effect.X, effect.Y, x, y) <= 20 {
			result = append(result, effect)
		}
	}
	return result
}

func (s *State) GetNearbyGroundEffectsInShow(x, y int32, mapID int16, showID int32) []*GroundEffect {
	s.effectAoiBuf = s.effectAoi.AppendNear(s.effectAoiBuf[:0], x, y, mapID, ViewRange)
	nearbyIDs := s.effectAoiBuf
	result := make([]*GroundEffect, 0, len(nearbyIDs))
	for _, id := range nearbyIDs {
		effect := s.groundEffects[id]
		if effect == nil || effect.MapID != mapID || effect.ShowID != showID {
			continue
		}
		if chebyshevDistance32(effect.X, effect.Y, x, y) <= 20 {
			result = append(result, effect)
		}
	}
	return result
}

func (s *State) HasGroundEffectAt(x, y int32, mapID int16, npcID int32) bool {
	s.effectAoiBuf = s.effectAoi.AppendNear(s.effectAoiBuf[:0], x, y, mapID, ViewRange)
	for _, id := range s.effectAoiBuf {
		effect := s.groundEffects[id]
		if effect != nil && effect.MapID == mapID && effect.X == x && effect.Y == y && effect.NpcID == npcID {
			return true
		}
	}
	return false
}

func (s *State) HasGroundEffectAtInShow(x, y int32, mapID int16, npcID int32, showID int32) bool {
	s.effectAoiBuf = s.effectAoi.AppendNear(s.effectAoiBuf[:0], x, y, mapID, ViewRange)
	for _, id := range s.effectAoiBuf {
		effect := s.groundEffects[id]
		if effect != nil && effect.MapID == mapID && effect.ShowID == showID && effect.X == x && effect.Y == y && effect.NpcID == npcID {
			return true
		}
	}
	return false
}

func (s *State) TickGroundEffects() []*GroundEffect {
	var expired []*GroundEffect
	for _, effect := range s.groundEffects {
		if effect.TicksLeft <= 0 {
			continue
		}
		effect.TicksLeft--
		if effect.TicksLeft <= 0 {
			expired = append(expired, effect)
		}
	}
	for _, effect := range expired {
		s.RemoveGroundEffect(effect.ID)
	}
	return expired
}

func chebyshevDistance32(x1, y1, x2, y2 int32) int32 {
	dx := x1 - x2
	if dx < 0 {
		dx = -dx
	}
	dy := y1 - y2
	if dy < 0 {
		dy = -dy
	}
	if dy > dx {
		return dy
	}
	return dx
}

// --- 家具 NPC 追蹤 ---

// GetFurnitureNpc 查詢道具 objectID 對應的家具 NPC objectID（0=不存在）。
func (s *State) GetFurnitureNpc(itemObjID int32) int32 {
	return s.furnitureNpcs[itemObjID]
}

// AddFurnitureNpc 註冊家具 NPC。
func (s *State) AddFurnitureNpc(itemObjID, npcObjID int32) {
	s.furnitureNpcs[itemObjID] = npcObjID
}

// FurnitureItem 查詢家具 NPC 對應的道具 objectID，不是家具時回傳 0。
func (s *State) FurnitureItem(npcObjID int32) int32 {
	for item, npc := range s.furnitureNpcs {
		if npc == npcObjID {
			return item
		}
	}
	return 0
}

// RemoveFurnitureNpc 移除家具 NPC 追蹤。
func (s *State) RemoveFurnitureNpc(itemObjID int32) {
	delete(s.furnitureNpcs, itemObjID)
}
