package world

import (
	"math/rand/v2"
	"sync/atomic"
	"time"
)

// npcIDCounter generates unique NPC object IDs.
// Starts at 200_000_000 to avoid collision with character DB IDs.
var npcIDCounter atomic.Int32

func init() {
	npcIDCounter.Store(200_000_000)
}

// NextNpcID returns a unique object ID for an NPC instance.
func NextNpcID() int32 {
	return npcIDCounter.Add(1)
}

const (
	NpcHiddenNone     = 0
	NpcHiddenSink     = 1
	NpcHiddenFly      = 2
	NpcHiddenIce      = 3
	NpcHiddenKirtas   = 4
	NpcHiddenShellman = 5
)

// NpcActionStatus 回傳 S_NPCPack 的動作狀態 byte。
func NpcActionStatus(npc *NpcInfo) byte {
	if npc == nil {
		return 0
	}
	if npc.HiddenStatus != NpcHiddenNone && npc.HiddenActionStatus != 0 {
		return npc.HiddenActionStatus
	}
	switch npc.HiddenStatus {
	case NpcHiddenSink:
		return 13
	case NpcHiddenFly, NpcHiddenIce, NpcHiddenShellman:
		return 4
	default:
		return npc.WeaponStatus
	}
}

// NpcFlyingByte 回傳 S_NPCPack 的飛行旗標（Java: S_NPCPack）：
// 飛行系外型在空中為 2、在地面為 1，其他外型為 0。
func NpcFlyingByte(npc *NpcInfo) byte {
	switch npc.GfxID {
	case 1024, 1204, 2353, 2363, 2544, 3631, 6697, 8180:
		if npc.HiddenStatus == NpcHiddenFly {
			return 2
		}
		return 1
	}
	return 0
}

// Chaser 是武器觸發的連續追擊（Java: L1Chaser）。
type Chaser struct {
	TargetID int32
	HitsLeft int
	Wait     int // 距離下一擊的 ticks
}

// NpcInfo holds runtime data for an NPC currently in-world.
// Accessed only from the game loop goroutine — no locks.
type NpcInfo struct {
	// 全世界的 NPC 每一圈都要看的欄位放在一起，照用到的順序剛好幾條快取線（64 位元組），不要從中間插入別的欄位。
	ID                     int32 // unique object ID (from NextNpcID)
	NpcID                  int32 // template ID
	GfxID                  int32
	ShowID                 int32
	X                      int32
	Y                      int32
	SpawnX                 int32
	SpawnY                 int32
	MapID                  int16
	Heading                int16
	Dead                   bool
	Mimicking              bool                    // 變形怪正在模仿玩家
	ChatActive             bool                    // 聊天計時器是否啟用
	ChatAppearStarted      bool                    // 是否已嘗試過出現聊天（防重複啟動）
	Impl                   string                  // L1Monster, L1Merchant, L1Guard, etc.
	AggroTarget            uint64                  // SessionID of hate target (0 = no target)，由仇恨列表驅動
	AttackTimer            int                     // ticks until next attack (cooldown)
	MoveTimer              int                     // ticks until next move towards target
	HateList               map[uint64]int32        // 仇恨列表 — key=SessionID, value=累積傷害仇恨值
	CompanionHate          map[int32]CompanionHate // 寵物、召喚獸造成的仇恨（key=牠們的 ID），不算進主人的 HateList
	ActiveDebuffs          map[int32]int           // skillID → 剩餘 ticks（NPC 不需 stat delta，只需計時）
	MobSkillDelayTicks     map[int]int             // mobskill act_no -> remaining reuseDelay ticks
	MobSkillTypeDelayTicks map[int]int             // mobskill type -> remaining type-level reuseDelay ticks
	PoisonDmgAmt           int32                   // 每次扣血量（0=無毒）
	PickupID               int32                   // 正要去撿的地上道具，0=沒有
	Held                   []HeldItem              // 怪物從地上撿走的道具，打倒牠會掉回地上
	DeleteTimer            int                     // ticks until S_RemoveObject is sent (Java: NPC_DELETION_TIME, default 10s = 50 ticks)
	MoveSpeed              int16                   // passive/move speed (ms, 0 = default)
	StandStill             bool                    // 沒有目標時站著不動
	HP                     int32
	MaxHP                  int32
	MP                     int32
	MaxMP                  int32
	LifeTicks              int // 召喚的怪物剩餘時間，0 代表不會自己消失
	HPRegen                NpcRegen
	MPRegen                NpcRegen

	Fed               map[int32]int32 // 玩家餵給怪物的道具與數量，打倒牠時取回
	Stock             map[int32]int32 // 守護神還能給出的材料
	RefillAt          time.Time       // 材料給完後可以補滿的時間
	BornNpcID         int32           // 出生時的模板；被打倒後變身的怪物重生時要變回來
	LightSize         byte            // 光源半徑（路燈 NPC 用，0=無光源）
	Name              string
	NameID            string // client string table key (e.g. "$936")
	Level             int16
	AC                int16
	STR               int16
	DEX               int16
	Intel             int16
	Exp               int32 // exp reward on kill
	Lawful            int32
	Size              string // "small" or "large"
	MR                int16
	Undead            bool
	UndeadType        int16
	TurnUndeadable    bool
	TurnUndeadableSet bool
	EraseImmune       bool // 緩速、魔力奪取、地面障礙、風之枷鎖無效
	Hard              bool
	CantResurrect     bool
	Resurrected       bool // 這次出生之後被復活過
	Agro              bool // true = aggressive, attacks players on sight
	Family            string
	AgroFamily        int16
	AtkDmg            int32 // damage per attack (simplified: Level + STR/3)
	Ranged            int16 // attack range (1 = melee, >1 = ranged attacker)
	AtkSpeed          int16 // attack animation speed (ms, 0 = default)
	AtkMagicSpeed     int16 // attack magic animation delay (ms, 0 = fallback)
	SubMagicSpeed     int16 // non-directional magic animation delay (ms, 0 = fallback)
	PoisonAtk         byte  // 怪物施毒能力（從模板載入）: 0=無, 1=傷害毒, 2=沉默毒, 4=麻痺毒
	FireRes           int16 // 火抗
	WaterRes          int16 // 水抗
	WindRes           int16 // 風抗
	EarthRes          int16 // 地抗
	WeakAttr          int16 // 害怕屬性 bitmask：1=地, 2=火, 4=水, 8=風
	DamageReduction   int32 // 每次受到的物理傷害固定減少的點數
	HitBonus          int16 // 普攻命中加成（等級有範圍的怪物抽到高等時）
	DmgBonus          int16 // 普攻傷害加成
	WeaponRequired    int32 // 副本武器需求：玩家右手裝備 item_id 必須等於此值才能造成傷害（0=不限）
	Behavior          NpcBehavior

	// Spawn data for respawning
	SpawnMapID   int16
	RespawnDelay int   // 重生秒數，0=不重生
	RespawnMin   int   // 最短重生秒數，0=固定用 RespawnDelay
	HomeX, HomeY int32 // 最初的出生點，重生時回到這附近；0=在整個出沒範圍重新挑
	MobGroupID   int32 // 群體 ID（隊長記憶，重生時重新建立群體）
	SpawnBaseX   int32 // spawnlist 原始中心 X
	SpawnBaseY   int32 // spawnlist 原始中心 Y
	SpawnCount   int
	SpawnRandomX int32
	SpawnRandomY int32
	SpawnLocX1   int32
	SpawnLocY1   int32
	SpawnLocX2   int32
	SpawnLocY2   int32
	SpawnAvoidPC bool
	SpawnNearPC  bool // 在同地圖隨機一位玩家的附近重生
	SpawnScreen  bool
	RoamLimit    int32 // 走到離出生點超過這個距離就傳回去，0 = 不限

	// State
	Summoned           bool // 臨時召喚的怪物（道具、陷阱、怪物技能、GM），屍體消失後從世界移除
	StressTest         bool // GM 壓力測試生的，.cleartest 只清這些
	NoDrop             bool // 不掉落模板設定的道具（Java: _storeDroped）；吃下或撿走的道具仍會掉
	RespawnTimer       int  // ticks remaining until respawn
	Provoked           bool // 已經有人動手打過，第一擊的額外仇恨只給一次
	HiddenStatus       int  // Java L1NpcInstance.HIDDEN_STATUS_*，0=none, 1=sink
	HiddenActionStatus byte // Java setStatus() for hidden NPC packs; 0 uses the default mapping.
	BuriedTicks        int  // 受傷鑽進地下多久了，以 tick 計；不會自己回血的怪物才算
	KirtasBarrierTicks int  // Java KIRTAS_Timer _barrierTime，以 200ms tick 計數。

	// AI state — 仇恨系統
	StuckTicks   int  // consecutive ticks blocked by another entity (for stuck detection)
	Docile       bool // 不主動攻擊任何人，見 Pacify
	Teleported   bool // 已經用過第一次瞬移
	WeaponStatus byte // 手上拿著武器時的動作狀態（變形怪模仿玩家時），0=空手
	PickupSteps  int  // 還願意為這件道具走幾步

	MobSkillUseCounts map[int]int // mobskill act_no -> successful uses (Java: _skillUseCount)

	// Idle wandering state (Java: _randomMoveDistance / _randomMoveDirection)
	WanderDist  int   // remaining tiles to walk in current wander direction
	WanderDir   int16 // current wander heading (0-7)
	WanderTimer int   // ticks until next wander step

	// 負面狀態（debuff）
	Paralyzed    bool // 麻痺/凍結/暈眩 — 跳過所有 AI 行為
	Sleeped      bool // 睡眠 — 跳過所有 AI 行為，受傷時解除
	WeaponBroken bool // 壞物術狀態；Java L1NpcInstance.isWeaponBreaked()

	ManaDrained           int32 // 玩家已經從這隻怪物吸走多少魔力，見 DrainMana
	ElementalFallDownAttr int16 // 弱化屬性降低的屬性：1=地, 2=火, 4=水, 8=風
	PolyOriginalGfxID     int32 // 變形術作用於 NPC 時保存原始 GFX，0=未變形

	// 家具系統
	FurnitureItemObjID int32 // 對應的道具 objectID（0 = 非家具 NPC）

	// 法術中毒系統（Java L1DamagePoison 對 NPC）
	PoisonDmgTimer    int    // 距下次扣血的 tick 計數（每 15 tick 扣一次）
	PoisonAttackerSID uint64 // 施毒者 SessionID（仇恨歸屬用）

	// NPC 聊天計時器（Java: L1NpcChatTimer）
	ChatTiming        int  // 目前啟用的聊天時機（0=出現, 1=死亡, 4=被攻擊）
	ChatDelayTicks    int  // 首次延遲剩餘 ticks（0=已開始）
	ChatStep          int  // 目前播放到第幾個 chatId (0-based)
	ChatIntervalTicks int  // 對話間隔剩餘 ticks
	ChatRepeatTicks   int  // 重複間隔剩餘 ticks
	ChatFirstAttack   bool // 是否已觸發過首次被攻擊聊天

	// 怪物群體系統（Java: L1MobGroupInfo）
	GroupInfo *MobGroupInfo // 所屬群體資訊（nil=不屬於任何群體）
	IsMinion  bool          // true=隊員（不獨立重生）

	// ShowID 副本實例隔離標籤（對應 Java L1NpcInstance.set_showId）。
	// 0 = 主世界（預設）；>=100 = 副本實例 ID。
	// AOI 過濾用：相同 ShowID 才互相可見（同 mapID 多副本實例隔離）。
	// 副本內生成的 NPC 必須由 QuestInstance 設定 ShowID；主世界 NPC 維持 0。

	// Transient 標記是否為「副本內暫態 NPC」（不進入持久化、副本結束時直接銷毀）。
	// 主世界生成的 NPC 預設 false。
	Transient bool

	Boss bool // 依週期出現的王
}

// MobGroupInfo 怪物群體運行時狀態。
// Java: L1MobGroupInfo — 記錄群體成員、隊長、解散規則。
type MobGroupInfo struct {
	Leader             *NpcInfo   // 隊長 NPC
	Members            []*NpcInfo // 所有成員（含隊長）
	RemoveGroupOnDeath bool       // 隊長死亡時是否解散群體
}

// CanReceiveDamageFrom 判斷 NPC 是否能被持有指定武器 item_id 的玩家造成傷害。
// 對應火龍窟副本「必須裝備真死亡騎士烈炎之劍」機制：副本怪設定 WeaponRequired，
// 玩家右手武器 item_id 不符時所有玩家來源傷害（近戰/技能/武器 proc）一律歸 0。
// weaponItemID = 0 表示空手或未持武器；NPC WeaponRequired = 0 表示不設限。
func (n *NpcInfo) CanReceiveDamageFrom(weaponItemID int32) bool {
	if n == nil {
		return false
	}
	if n.WeaponRequired == 0 {
		return true
	}
	return weaponItemID == n.WeaponRequired
}

// HasDebuff 檢查 NPC 是否有指定 debuff。
func (n *NpcInfo) HasDebuff(skillID int32) bool {
	if n.ActiveDebuffs == nil {
		return false
	}
	_, ok := n.ActiveDebuffs[skillID]
	return ok
}

// AddDebuff 對 NPC 施加 debuff（skillID → ticks）。
func (n *NpcInfo) AddDebuff(skillID int32, ticks int) {
	if n.ActiveDebuffs == nil {
		n.ActiveDebuffs = make(map[int32]int)
	}
	n.ActiveDebuffs[skillID] = ticks
}

// RemoveDebuff 移除 NPC 的指定 debuff。
func (n *NpcInfo) RemoveDebuff(skillID int32) {
	if n.ActiveDebuffs != nil {
		delete(n.ActiveDebuffs, skillID)
	}
}

// ScheduleRespawn 排定重生時間：最短與最長之間隨機（Java: L1Spawn.calcRespawnDelay）；不重生的不排。
func (n *NpcInfo) ScheduleRespawn() {
	if n.RespawnDelay <= 0 {
		return
	}
	seconds := n.RespawnDelay
	if n.RespawnMin > 0 && n.RespawnMin < seconds {
		seconds = n.RespawnMin + rand.IntN(seconds-n.RespawnMin)
	}
	n.RespawnTimer = seconds * 5
}
