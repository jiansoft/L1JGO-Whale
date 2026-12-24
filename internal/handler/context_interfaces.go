package handler

import (
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/ipban"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// AttackRequest is queued by the handler and processed by CombatSystem in Phase 2.
type AttackRequest struct {
	AttackerSessionID uint64
	TargetID          int32
	IsMelee           bool  // true=melee (C_ATTACK), false=ranged (C_FAR_ATTACK)
	TargetX           int32 // 客戶端封包附帶的目標座標（目標不存在或已死亡時朝這裡空揮）
	TargetY           int32
	FromClient        bool // true=玩家的攻擊封包；false=系統內部產生的攻擊
}

// CombatQueue accepts attack requests from handlers for deferred Phase 2 processing.
// 也提供 HandleNpcDeath / AddExp 給 handler 內其他檔案呼叫（weapon_skill, gmcommand）。
type CombatQueue interface {
	QueueAttack(req AttackRequest)
	// HandleNpcDeath 處理 NPC 死亡（經驗、掉落、移除）。
	HandleNpcDeath(npc *world.NpcInfo, killer *world.PlayerInfo, nearby []*world.PlayerInfo) *NpcKillResult
	// AddExp 增加經驗值並檢查升級。
	AddExp(player *world.PlayerInfo, expGain int32)
	// ExecuteRangedAttackOnNpc 同步執行一次完整的弓箭物理攻擊（不經佇列）。
	// 對齊 Java `cha.onAction(srcpc)` 走 L1AttackPc 弓箭流程：消耗箭矢、命中/傷害骰、武器效果觸發、廣播、扣血、仇恨。
	// 供三重矢（skill 132）等需要在當前 tick 內連發多次完整攻擊的技能呼叫。
	ExecuteRangedAttackOnNpc(player *world.PlayerInfo, npcID int32)
}

// SkillRequest is queued by the handler and processed by SkillSystem in Phase 2.
type SkillRequest struct {
	SessionID  uint64
	SkillID    int32
	TargetID   int32
	TargetX    int32
	TargetY    int32
	MapID      int32
	BookmarkID int32
	SummonID   int32
	TargetName string
	Text       string
}

// SkillManager 處理技能執行、buff 管理、buff 計時。由 system.SkillSystem 實作。
type SkillManager interface {
	// QueueSkill 將技能請求排入佇列（Phase 2 處理）。
	QueueSkill(req SkillRequest)
	// CancelAllBuffs 移除目標所有可取消的 buff（Cancellation 效果）。
	CancelAllBuffs(target *world.PlayerInfo)
	// ClearAllBuffsOnDeath 死亡時清除所有 buff（含不可取消的）。
	ClearAllBuffsOnDeath(target *world.PlayerInfo)
	// GMClearAllStatuses GM 強制清除所有狀態：全部 buff + 中毒 + 詛咒 + 控制狀態 + 客戶端通知。
	GMClearAllStatuses(target *world.PlayerInfo)
	// TickPlayerBuffs 每 tick 遞減 buff 計時器並處理到期。
	TickPlayerBuffs(p *world.PlayerInfo)
	// RemoveBuffAndRevert 移除指定 buff 並還原屬性。
	RemoveBuffAndRevert(target *world.PlayerInfo, skillID int32)
	// ApplyNpcDebuff NPC 對玩家施放 debuff 技能（麻痺/睡眠/減速等）。
	ApplyNpcDebuff(target *world.PlayerInfo, skill *data.SkillInfo)
	// CancelAbsoluteBarrier 解除絕對屏障（攻擊/施法/使用道具時）。
	CancelAbsoluteBarrier(player *world.PlayerInfo)
	// CancelInvisibility 解除隱身（攻擊/施法時自動觸發）。
	CancelInvisibility(player *world.PlayerInfo)
	// ApplyGMBuff GM 強制套用 buff（繞過已學/MP/材料驗證）。
	ApplyGMBuff(player *world.PlayerInfo, skillID int32) bool
	// RevertBuffStats 還原 buff 的所有屬性修改。
	RevertBuffStats(target *world.PlayerInfo, buff *world.ActiveBuff)
	// ConsumeSkillResources 扣除 MP/HP/材料並設定冷卻。
	ConsumeSkillResources(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo)
	// ApplyBuffStats 套用 buff 的所有屬性加成（靜默，不發送封包）。供登入恢復 buff 使用。
	ApplyBuffStats(player *world.PlayerInfo, buff *world.ActiveBuff)
	// ApplyJoyOfPainBacklash 觸發疼痛的歡愉反傷（攻擊者已持有 buff 218 時對攻擊者扣 HP 並消耗 buff）。
	// Java: L1PcInstance.receiveDamage:2737-2773 對所有 PC→PC 傷害源觸發；Go 既有 skill 路徑已接，
	// 此介面方法供 pvp.go melee/ranged 等通用傷害路徑共用。
	ApplyJoyOfPainBacklash(attacker, target *world.PlayerInfo, nearby []*world.PlayerInfo)
}

// DeathManager 處理玩家死亡與重生。由 system.DeathSystem 實作。
type DeathManager interface {
	// KillPlayer 處理玩家死亡（動畫、掉落、經驗懲罰、清 buff）。
	KillPlayer(player *world.PlayerInfo)
	// KillPlayerBy 同 KillPlayer，killer 是造成最後一擊的玩家：會算 PK，也用於安全區、戰鬥區與新手保護的判斷。
	KillPlayerBy(player, killer *world.PlayerInfo)
	// KillPlayerByEffect 同 KillPlayerBy，但死於 owner 留下的地面效果，不算 PK。
	KillPlayerByEffect(player, owner *world.PlayerInfo)
	// ProcessRestart 處理死亡重生（回城、重建 Known）。
	ProcessRestart(sess *net.Session, player *world.PlayerInfo)
	// ClearPlayerTomb 清除玩家死亡時生成的墓碑。
	ClearPlayerTomb(player *world.PlayerInfo)
}

// NpcKillResult is returned by ProcessMeleeAttack/ProcessRangedAttack when an NPC
// dies. CombatSystem uses it to emit EntityKilled events on the bus.
type NpcKillResult struct {
	KillerSessionID uint64
	KillerCharID    int32
	NpcID           int32 // world NPC object ID
	NpcTemplateID   int32 // NPC template ID from spawn data
	ExpGained       int32
	MapID           int16
	X, Y            int32
}

// TradeManager 處理交易邏輯。由 system.TradeSystem 實作。
type TradeManager interface {
	// InitiateTrade 向目標發送交易確認對話框。
	InitiateTrade(sess *net.Session, player, target *world.PlayerInfo)
	// HandleYesNo 處理交易確認回應。
	HandleYesNo(sess *net.Session, player *world.PlayerInfo, partnerID int32, accepted bool)
	// AddItem 將物品加入交易視窗。
	AddItem(sess *net.Session, player *world.PlayerInfo, objectID, count int32)
	// Accept 確認交易。
	Accept(sess *net.Session, player *world.PlayerInfo)
	// Cancel 取消交易（由主動取消方呼叫）。
	Cancel(player *world.PlayerInfo)
	// CancelIfActive 若正在交易則取消（傳送、移動、開商店等呼叫）。
	CancelIfActive(player *world.PlayerInfo)
}

// PartyManager 處理隊伍邏輯（一般隊伍 + 聊天隊伍）。由 system.PartySystem 實作。
type PartyManager interface {
	// Invite 發送一般隊伍邀請（type 0=普通, 1=自動分配）。
	Invite(sess *net.Session, player *world.PlayerInfo, targetID int32, partyType byte)
	// ChatInvite 發送聊天隊伍邀請（type 2）。
	ChatInvite(sess *net.Session, player *world.PlayerInfo, targetName string)
	// TransferLeader 轉移隊長（type 3）。
	TransferLeader(sess *net.Session, player *world.PlayerInfo, targetID int32)
	// ShowPartyInfo 顯示隊伍成員 HTML 對話框。
	ShowPartyInfo(sess *net.Session, player *world.PlayerInfo)
	// Leave 自願離開隊伍。
	Leave(player *world.PlayerInfo)
	// BanishMember 踢除隊員（隊長專用，依名稱）。
	BanishMember(sess *net.Session, player *world.PlayerInfo, targetName string)

	// ChatKick 踢除聊天隊伍成員。
	ChatKick(sess *net.Session, player *world.PlayerInfo, targetName string)
	// ChatLeave 離開聊天隊伍。
	ChatLeave(player *world.PlayerInfo)
	// ShowChatPartyInfo 顯示聊天隊伍成員 HTML 對話框。
	ShowChatPartyInfo(sess *net.Session, player *world.PlayerInfo)

	// InviteResponse 處理一般隊伍邀請的 Yes/No 回應（953/954）。
	InviteResponse(player *world.PlayerInfo, inviterID int32, accepted bool)
	// ChatInviteResponse 處理聊天隊伍邀請的 Yes/No 回應（951）。
	ChatInviteResponse(player *world.PlayerInfo, inviterID int32, accepted bool)

	// UpdateMiniHP 廣播 HP 變化到隊伍成員。
	UpdateMiniHP(player *world.PlayerInfo)
	// RefreshPositions 發送位置更新到該玩家的隊伍。
	RefreshPositions(player *world.PlayerInfo)
}

// ClanManager 處理血盟邏輯。由 system.ClanSystem 實作。
type ClanManager interface {
	// Create 建立新血盟。
	Create(sess *net.Session, player *world.PlayerInfo, clanName string)
	// JoinRequest 發送加入血盟請求（面對面機制）。
	JoinRequest(sess *net.Session, player *world.PlayerInfo)
	// JoinResponse 處理加入血盟的 Yes/No 回應（97）。
	JoinResponse(sess *net.Session, responder *world.PlayerInfo, applicantCharID int32, accepted bool)
	// ApproveApplicant 核准推薦血盟的入盟申請。
	ApproveApplicant(sess *net.Session, responder, applicant *world.PlayerInfo)
	// Leave 離開或解散血盟。
	Leave(sess *net.Session, player *world.PlayerInfo, clanNamePkt string)
	// BanMember 驅逐血盟成員。
	BanMember(sess *net.Session, player *world.PlayerInfo, targetName string)
	// ShowClanInfo 顯示血盟資訊。
	ShowClanInfo(sess *net.Session, player *world.PlayerInfo)
	// UpdateSettings 更新血盟公告或成員備註。
	UpdateSettings(sess *net.Session, player *world.PlayerInfo, dataType byte, content string)
	// ChangeRank 變更成員階級。
	ChangeRank(sess *net.Session, player *world.PlayerInfo, rank int16, targetName string)
	// SetTitle 設定稱號。
	SetTitle(sess *net.Session, player *world.PlayerInfo, charName, title string)
	// HealMember 處理血盟飽食度 HP 回復。
	HealMember(sess *net.Session, player *world.PlayerInfo, addHP int32)
	// UploadEmblem 上傳盟徽。
	UploadEmblem(sess *net.Session, player *world.PlayerInfo, emblemData []byte)
	// SetEmblemVisible 開關盟徽顯示，只有盟主可以用。
	SetEmblemVisible(player *world.PlayerInfo, visible bool)
	// DownloadEmblem 下載盟徽。
	DownloadEmblem(sess *net.Session, emblemID int32)
}

// SummonManager 處理召喚技能邏輯（召喚/馴服/殭屍/歸返自然）。由 system.SummonSystem 實作。
type SummonManager interface {
	// ExecuteSummonMonster 處理技能 51 召喚怪物。
	ExecuteSummonMonster(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, targetID int32)
	// ExecuteElementalSummon 處理技能 154/162 召喚屬性精靈。
	ExecuteElementalSummon(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo)
	// ExecuteTamingMonster 處理技能 36 馴服怪物。
	ExecuteTamingMonster(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, targetID int32)
	// ExecuteCreateZombie 處理技能 41 創造殭屍。
	ExecuteCreateZombie(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, targetID int32)
	// ExecuteReturnToNature 處理技能 145 歸返自然。
	ExecuteReturnToNature(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo, targetID int32)
	// DismissSummon 自願解散召喚獸。
	DismissSummon(sum *world.SummonInfo, player *world.PlayerInfo)
}

// PolymorphManager 處理變身邏輯（變身/解除、裝備相容檢查）。由 system.PolymorphSystem 實作。
type PolymorphManager interface {
	// DoPoly 將玩家變身為指定形態。cause: PolyCauseMagic(1)/PolyCauseGM(2)/PolyCauseNPC(4)。
	DoPoly(player *world.PlayerInfo, polyID int32, durationSec int, cause int)
	// UndoPoly 解除玩家變身，恢復原始外觀。
	UndoPoly(player *world.PlayerInfo)
	// UsePolyScroll 處理變身卷軸使用。monsterName="" 表示取消變身。
	UsePolyScroll(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem, monsterName string)
	// UseDirectPolyScroll 處理使用後不開清單、直接變身的特殊卷軸。
	UseDirectPolyScroll(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem)
	// UsePolySkill 處理變形術技能選擇對話框結果。
	UsePolySkill(sess *net.Session, player *world.PlayerInfo, monsterName string)
}

// PvPManager 處理 PvP 戰鬥邏輯（PvP 攻擊、粉紅名、善惡值、PK 擊殺）。由 system.PvPSystem 實作。
type PvPManager interface {
	// HandlePvPAttack 處理近戰 PvP 攻擊。
	HandlePvPAttack(attacker, target *world.PlayerInfo)
	// HandlePvPFarAttack 處理遠程 PvP 攻擊。
	HandlePvPFarAttack(attacker, target *world.PlayerInfo)
	// TriggerPinkName 依 Java L1PinkName.onAction 觸發粉紅名判定。
	TriggerPinkName(attacker, target *world.PlayerInfo)
	// AddLawfulFromNpc 根據 NPC 善惡值增加擊殺者善惡值。
	AddLawfulFromNpc(killer *world.PlayerInfo, npcLawful int32)
}

// MailManager 處理信件邏輯（讀取/寫入/刪除/搬移）。由 system.MailSystem 實作。
type MailManager interface {
	// OpenMailbox 載入並發送信件列表。
	OpenMailbox(sess *net.Session, player *world.PlayerInfo, mailType int16)
	// ReadMail 讀取信件內容並標記已讀。
	ReadMail(sess *net.Session, player *world.PlayerInfo, mailID int32, mailType int16)
	// SendMail 寄出一封一般信件。
	SendMail(sess *net.Session, player *world.PlayerInfo, receiverName string, rawText []byte)
	// SendClanMail 寄出血盟信件給全體盟員。
	SendClanMail(sess *net.Session, player *world.PlayerInfo, clanName string, rawText []byte)
	// SendLetter 用信紙寄信，寄出後消耗一張。
	SendLetter(sess *net.Session, player *world.PlayerInfo, paper *world.InvItem, receiver string, rawText []byte)
	// DeleteMail 刪除單封信件。
	DeleteMail(sess *net.Session, player *world.PlayerInfo, mailID int32, subtype byte)
	// MoveToStorage 搬移信件至保管箱。
	MoveToStorage(sess *net.Session, player *world.PlayerInfo, mailID int32, subtype byte)
	// BulkDelete 批次刪除信件。
	BulkDelete(sess *net.Session, player *world.PlayerInfo, subtype byte, mailIDs []int32)
}

// ShopManager 處理 NPC 商店交易邏輯（購買/販賣）。由 system.ShopSystem 實作。
type ShopManager interface {
	// BuyFromNpc 處理玩家從 NPC 購買物品。npc 用於稅金計算（城堡/城鎮歸屬）。
	BuyFromNpc(sess *net.Session, r *packet.Reader, count int, player *world.PlayerInfo, shop *data.Shop, npc *world.NpcInfo)
	// SellToNpc 處理玩家向 NPC 販賣物品。
	SellToNpc(sess *net.Session, r *packet.Reader, count int, player *world.PlayerInfo, shop *data.Shop)
	// TaxRate 回傳向這個 NPC 購物時要加收的稅率（百分比）。
	TaxRate(npc *world.NpcInfo) int32
}

// CraftManager 處理 NPC 製作邏輯（材料驗證、消耗、生產）。由 system.CraftSystem 實作。
type CraftManager interface {
	// HandleCraftEntry 製作入口：檢查材料、顯示批量對話或執行製作。
	HandleCraftEntry(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, recipe *data.CraftRecipe, action string)
	// ExecuteCraft 執行製作：驗證材料、消耗、生產物品。
	ExecuteCraft(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, recipe *data.CraftRecipe, amount int32)
}

// NpcScriptManager 執行 npc_scripts.yaml 的動作（製作、任務、有條件的傳送）。由 system.NpcScriptSystem 實作。
type NpcScriptManager interface {
	// RunNpcScript 執行符合條件的腳本，沒有則回傳 false；amount 為 0 是點選對話，大於 0 是輸入的製作份數。
	RunNpcScript(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, action string, amount int32) bool
	// TalkNpcScript 依玩家狀態顯示點擊 NPC 時的對話頁，沒有適用的對話時回傳 false。
	TalkNpcScript(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo) bool
	// FeedNpc 把材料交給怪物，怪物不需要時回傳 false。
	FeedNpc(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, item *world.InvItem, count int32) bool
	// TalkFollower 顯示點擊護送任務跟隨者時的對話頁。
	TalkFollower(player *world.PlayerInfo, f *world.FollowerInfo)
	// UseItemScript 執行道具的腳本或合成，道具沒有設定時回傳 false；targetObjID 是玩家選擇的另一件道具。
	UseItemScript(sess *net.Session, player *world.PlayerInfo, item *world.InvItem, info *data.ItemInfo, targetObjID int32) bool
}

// PetLifecycleManager 處理寵物生命週期邏輯（召喚/收回/解放/死亡/經驗/指令）。由 system.PetSystem 實作。
type PetLifecycleManager interface {
	// UsePetCollar 使用寵物項圈召喚寵物（或收回已召喚的寵物）。
	UsePetCollar(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem)
	// HandlePetAction 處理寵物控制指令（攻擊/防禦/待機/解放等）。
	HandlePetAction(sess *net.Session, player *world.PlayerInfo, pet *world.PetInfo, action string)
	// HandlePetNameChange 處理寵物改名。
	HandlePetNameChange(sess *net.Session, player *world.PlayerInfo, petID int32, newName string)
	// DismissPet 解放寵物（轉為野生 NPC）。
	DismissPet(pet *world.PetInfo, player *world.PlayerInfo)
	// CollectPet 收回寵物至項圈（儲存 DB）。
	CollectPet(pet *world.PetInfo, player *world.PlayerInfo)
	// DepositPets 把身邊的寵物全部收回項圈（寵物保管所）。
	DepositPets(player *world.PlayerInfo)
	// OpenPetList 顯示可以領取的寵物（寵物保管所）。
	OpenPetList(sess *net.Session, player *world.PlayerInfo, npcObjID int32)
	// WithdrawPets 領出指定項圈的寵物並收費（寵物保管所）。
	WithdrawPets(sess *net.Session, player *world.PlayerInfo, collarIDs []int32)
	// PetDie 處理寵物死亡（經驗懲罰、動畫）。
	PetDie(pet *world.PetInfo)
	// AddPetExp 增加寵物經驗值並處理升級。
	AddPetExp(pet *world.PetInfo, expGain int32)
	// PetExpPercent 計算寵物經驗百分比（0-100）。
	PetExpPercent(pet *world.PetInfo) int
	// CalcUsedPetCost 計算玩家已使用的寵物/召喚獸 CHA 消耗。
	CalcUsedPetCost(charID int32) int
	// GiveToPet 處理給予寵物物品（裝備/進化）。
	GiveToPet(sess *net.Session, player *world.PlayerInfo, pet *world.PetInfo, invItem *world.InvItem)
	// TameNpc 處理馴服野生 NPC 為寵物。
	TameNpc(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo)
	// UsePetItem 處理寵物裝備穿脫。
	UsePetItem(sess *net.Session, pet *world.PetInfo, listNo int)
}

// HauntedHouseManager 鬼屋副本管理器。由 system.HauntedHouseSystem 實作。
type HauntedHouseManager interface {
	// AddMember 嘗試讓玩家加入鬼屋副本。
	AddMember(sess *net.Session, player *world.PlayerInfo)
	// OnGoalReached 處理玩家觸碰終點鬼火（NPC 81171）。
	OnGoalReached(sess *net.Session, player *world.PlayerInfo)
	// RemoveOnDisconnect 玩家斷線時移除。
	RemoveOnDisconnect(player *world.PlayerInfo)
	// GiveReward 給予鬼屋獎品。
	GiveReward(sess *net.Session, player *world.PlayerInfo)
}

// PolyRaceManager 寵物競速。由 system.PolyRaceSystem 實作。
type PolyRaceManager interface {
	// Join 報名參加；人數足夠時詢問預約的玩家要不要進場。
	Join(sess *net.Session, player *world.PlayerInfo)
	// Answer 回應進場確認。
	Answer(player *world.PlayerInfo, accepted bool)
	// Moved 玩家在賽場走了一步。
	Moved(player *world.PlayerInfo)
	// Leave 玩家離線時退出比賽與預約。
	Leave(player *world.PlayerInfo)
}

// TownManager 村莊居民、村長、稅率與福利金。由 system.TownSystem 實作。
type TownManager interface {
	// Talk 顯示村莊管理人與副村長的對話頁，不是這兩種 NPC 時回傳 false。
	Talk(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo) bool
	// Action 處理村莊管理人的對話動作，不是村莊的動作時回傳 false。
	Action(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, action string) bool
	// TaxRate 回傳在這個商人買東西要多付的村莊稅率（百分比），不屬於村莊時為 0。
	TaxRate(npcID int32) int32
	// AddSales 把營業額算進商人所在的村莊。
	AddSales(npcID int32, sales int64)
}

// WorldLeaver 讓玩家離開世界：收拾同伴、交易、隊伍、副本與倉庫鎖並存檔。
// 斷線與切換角色共用同一套流程，由 system.InputSystem 實作。
type WorldLeaver interface {
	LeaveWorld(sess *net.Session) *world.PlayerInfo
}

// SessionManager 管理連線；由 system.InputSystem 實作。
type SessionManager interface {
	// KickAccount 讓一個帳號的所有連線斷線，回傳斷了幾條。
	KickAccount(account string) int
	// BlockIPs 更新封鎖的 IP：新連線直接拒絕，已經連上的斷線。回傳斷了幾條。
	BlockIPs(list ipban.List) int
}

// ShutdownManager 倒數關閉伺服器；由 system.ShutdownSystem 實作。
type ShutdownManager interface {
	Schedule(after time.Duration)
	Cancel() bool
}

// DragonSlayerManager 管理屠龍副本；由 system.DragonSlayerSystem 實作。
type DragonSlayerManager interface {
	// FreeGates 回報安塔瑞斯、法利昂、林德拜爾、巴拉卡斯有沒有空的副本。
	FreeGates() [4]bool
	// OpenPortal 消耗一把龍之鑰匙，在玩家面前開啟龍之門扉。
	OpenPortal(sess *net.Session, player *world.PlayerInfo, gate int32)
	// Talk 處理點擊龍之門扉、棲息地出入口與巨龍谷入口。
	Talk(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo)
}

// QuestWorldManager 任務副本世界管理器（MISS-P0-003）。由 system.QuestWorldSystem 實作。
// 對應 Java WorldQuest 單例。
type QuestWorldManager interface {
	// Enter 建立新副本實例並讓玩家進入；回傳新建的實例，找不到副本定義回 nil。
	Enter(player *world.PlayerInfo, dungeonID int32) *world.QuestInstance
	// Exit 玩家退出當前所在副本；回傳是否實際從副本移出。
	Exit(player *world.PlayerInfo) bool
	// RemoveOnDisconnect 玩家斷線時從副本移出（若該玩家正在副本內）。
	RemoveOnDisconnect(player *world.PlayerInfo)
	// OnNpcDeath 副本內 NPC 死亡時觸發；用於更新 round 進度與觸發 on_round_clear。
	OnNpcDeath(npc *world.NpcInfo)
	// IsDungeonItem 回報道具是否只能在副本內持有（離開副本就刪除）。
	IsDungeonItem(itemID int32) bool
}

// DollManager 處理魔法娃娃召喚/解散/屬性加成。由 system.DollSystem 實作。
type DollManager interface {
	// UseDoll 處理使用魔法娃娃物品（召喚或收回）。
	UseDoll(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem, dollDef *data.DollDef)
	// DismissDoll 解散魔法娃娃（還原加成、移除、廣播）。
	DismissDoll(doll *world.DollInfo, player *world.PlayerInfo)
	// RemoveDollBonuses 僅還原娃娃屬性加成（不移除世界實體）。
	RemoveDollBonuses(player *world.PlayerInfo, doll *world.DollInfo)
}

// HierarchManager 處理隨身祭司召喚/解散。由 system.HierarchSystem 實作。
type HierarchManager interface {
	// UseHierarch 處理使用隨身祭司物品（召喚或收回）。
	UseHierarch(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem, def *data.HierarchDef)
}

// PetMatchManager 處理寵物比賽系統（報名/比賽/獎勵）。由 system.PetMatchSystem 實作。
type PetMatchManager interface {
	// EnterPetMatch 報名寵物比賽：驗證 → 召喚寵物 → 傳送到競技場。
	EnterPetMatch(sess *net.Session, player *world.PlayerInfo, amuletObjID int32) bool
	// TickPetMatches 每 tick 呼叫：檢查就緒狀態、比賽進行、超時判定。
	TickPetMatches()
}

// ItemGroundManager 處理物品地面操作（銷毀、掉落、撿取）。由 system.ItemGroundSystem 實作。
type ItemGroundManager interface {
	// DestroyItem 銷毀背包中的物品。
	DestroyItem(sess *net.Session, player *world.PlayerInfo, objectID, count int32)
	// DropItem 將物品掉落至地面。
	DropItem(sess *net.Session, player *world.PlayerInfo, objectID, count int32)
	// PickupItem 從地面撿取物品。
	PickupItem(sess *net.Session, player *world.PlayerInfo, objectID int32)
}

// WarehouseManager 處理倉庫邏輯（存入/領出、DB 操作、血盟鎖定）。由 system.WarehouseSystem 實作。
type WarehouseManager interface {
	// OpenWarehouse 載入倉庫並發送物品列表。
	OpenWarehouse(sess *net.Session, player *world.PlayerInfo, npcObjID int32, whType int16)
	// OpenWarehouseDeposit 開啟倉庫存入介面（與 OpenWarehouse 相同，客戶端內建 tab）。
	OpenWarehouseDeposit(sess *net.Session, player *world.PlayerInfo, npcObjID int32, whType int16)
	// OpenClanWarehouse 開啟血盟倉庫（含權限驗證+單人鎖定）。
	OpenClanWarehouse(sess *net.Session, player *world.PlayerInfo, npcObjID int32)
	// HandleWarehouseOp 處理倉庫存入/領出操作。
	HandleWarehouseOp(sess *net.Session, r *packet.Reader, resultType byte, count int, player *world.PlayerInfo)
	// SendClanWarehouseHistory 發送血盟倉庫歷史記錄。
	SendClanWarehouseHistory(sess *net.Session, clanID int32)
}

// EquipManager 處理裝備邏輯（穿脫武器/防具、套裝系統、屬性計算）。由 system.EquipSystem 實作。
type EquipManager interface {
	// EquipWeapon 裝備武器或脫下已裝備的武器。
	EquipWeapon(sess *net.Session, player *world.PlayerInfo, item *world.InvItem, info *data.ItemInfo)
	// EquipArmor 裝備防具或脫下已裝備的防具。
	EquipArmor(sess *net.Session, player *world.PlayerInfo, item *world.InvItem, info *data.ItemInfo)
	// UnequipSlot 脫下指定欄位的裝備。
	UnequipSlot(sess *net.Session, player *world.PlayerInfo, slot world.EquipSlot)
	// FindEquippedSlot 找到物品所在的裝備欄位。
	FindEquippedSlot(player *world.PlayerInfo, item *world.InvItem) world.EquipSlot
	// RecalcEquipStats 重新計算裝備屬性並發送更新封包。
	RecalcEquipStats(sess *net.Session, player *world.PlayerInfo)
	// InitEquipStats 進入世界時初始化裝備屬性（偵測套裝 + 設定基礎 AC + 計算裝備加成，不發送封包）。
	InitEquipStats(player *world.PlayerInfo)
	// SendEquipList 發送裝備欄位列表封包。
	SendEquipList(sess *net.Session, player *world.PlayerInfo)
}

// ItemUseManager 處理物品使用邏輯（消耗品、衝裝、鑑定、技能書、傳送卷軸、掉落）。由 system.ItemUseSystem 實作。
type ItemUseManager interface {
	// UseConsumable 處理消耗品使用（藥水、食物）。回傳 true 表示已消耗。
	UseConsumable(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem, itemInfo *data.ItemInfo) bool
	// EnchantItem 處理衝裝卷軸使用。
	EnchantItem(sess *net.Session, r *packet.Reader, player *world.PlayerInfo, scroll *world.InvItem, scrollInfo *data.ItemInfo)
	// IdentifyItem 處理鑑定卷軸使用。
	IdentifyItem(sess *net.Session, r *packet.Reader, player *world.PlayerInfo, scroll *world.InvItem)
	// UseSpellBook 處理技能書使用。
	UseSpellBook(sess *net.Session, player *world.PlayerInfo, item *world.InvItem, itemInfo *data.ItemInfo)
	// UseResurrectionScroll 處理復活卷軸使用。
	UseResurrectionScroll(sess *net.Session, player *world.PlayerInfo, item *world.InvItem, targetObjID int32) bool
	// UseBlankMagicScroll 處理空白魔法卷軸寫入技能。
	UseBlankMagicScroll(sess *net.Session, player *world.PlayerInfo, item *world.InvItem, selectedSkillIndex int) bool
	// UseMagicScroll 處理封入魔法的卷軸施放。
	UseMagicScroll(sess *net.Session, player *world.PlayerInfo, item *world.InvItem, itemInfo *data.ItemInfo, targetObjID int32, targetX, targetY int16) bool
	// UseDissolution 處理溶解劑。
	UseDissolution(sess *net.Session, player *world.PlayerInfo, item *world.InvItem, targetObjID int32) bool
	// UseWhetstone 處理磨刀石修復武器/防具耐久。
	UseWhetstone(sess *net.Session, player *world.PlayerInfo, item *world.InvItem, targetObjID int32) bool
	// UseTeleportScroll 處理傳送卷軸使用。
	UseTeleportScroll(sess *net.Session, r *packet.Reader, player *world.PlayerInfo, item *world.InvItem)
	// UseHomeScroll 處理回家卷軸使用。
	UseHomeScroll(sess *net.Session, player *world.PlayerInfo, item *world.InvItem)
	// UseWand 處理魔杖使用（充能扣減、效果觸發）。
	// targetObjID/targetX/targetY 僅在 spell_long 類魔杖（烏木、楓木）時有值。
	UseWand(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem,
		targetObjID int32, targetX, targetY int16)
	// UseFixedTeleportScroll 處理指定傳送卷軸使用。
	UseFixedTeleportScroll(sess *net.Session, player *world.PlayerInfo, item *world.InvItem, itemInfo *data.ItemInfo)
	// GiveDrops 為擊殺的 NPC 擲骰掉落物品（支援自動分配隊伍）。
	GiveDrops(killer *world.PlayerInfo, npc *world.NpcInfo)
	// ApplyHaste 套用加速效果。
	ApplyHaste(sess *net.Session, player *world.PlayerInfo, durationSec int, gfxID int32)
	// BroadcastEffect 向自己和附近玩家廣播特效。
	BroadcastEffect(sess *net.Session, player *world.PlayerInfo, gfxID int32)
	// ConsumeBoxItem 消耗 1 個寶箱物品。
	ConsumeBoxItem(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem)
	// GiveBoxReward 給予開箱獎勵物品。
	GiveBoxReward(sess *net.Session, player *world.PlayerInfo, getItemID int32, minCount, maxCount int32, bless, enchant int8, broadcast bool)
	// OpenTreasureBox 打開寶箱：檢查職業、冷卻與背包空間後給予內容物。
	OpenTreasureBox(sess *net.Session, player *world.PlayerInfo, item *world.InvItem, info *data.ItemInfo, box *data.TreasureBox)
	// ActivateVIP 啟用 VIP 物品效果（同 type 互斥）。
	ActivateVIP(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem, vip *data.ItemVIP)
}

// RankingEntry 排名項目。
type RankingEntry struct {
	Name  string
	Value int64
}

// RankingChecker 提供四大排名查詢。由 system.RankingSystem 實作。
type RankingChecker interface {
	// IsHero 檢查玩家是否在英雄排名中（TOP10 或任一職業 TOP3）。
	IsHero(name string) bool
	// GetHeroAll 全職業 TOP10。
	GetHeroAll() []RankingEntry
	// GetHeroClass 指定職業 TOP3（0=王族..7=戰士）。
	GetHeroClass(classType int) []RankingEntry
	// GetClanRanking 血盟 TOP10。
	GetClanRanking() []RankingEntry
	// GetKillRanking 擊殺 TOP10。
	GetKillRanking() []RankingEntry
	// GetDeathRanking 死亡 TOP10。
	GetDeathRanking() []RankingEntry
	// GetWealthRanking 財富 TOP10。
	GetWealthRanking() []RankingEntry
}

// RefineInput 精煉要消耗的一筆道具。
type RefineInput struct {
	ObjectID int32
	Count    int32
}

// NpcServiceManager 處理 NPC 服務邏輯（治療、附魔、變身、傳送、升級）。由 system.NpcServiceSystem 實作。
type NpcServiceManager interface {
	// NpcFullHeal 處理 NPC 完整治療。
	NpcFullHeal(sess *net.Session, player *world.PlayerInfo, npcID int32)
	// NpcWeaponEnchant 處理 NPC 武器附魔。
	NpcWeaponEnchant(sess *net.Session, player *world.PlayerInfo)
	// NpcArmorEnchant 處理 NPC 防具附魔。
	NpcArmorEnchant(sess *net.Session, player *world.PlayerInfo)
	// NpcPoly 處理 NPC 變身服務。
	NpcPoly(sess *net.Session, player *world.PlayerInfo, polyID int32)
	// NpcTeleportWithCost 處理 NPC 傳送（扣費 + 傳送）。
	NpcTeleportWithCost(sess *net.Session, player *world.PlayerInfo, dest *data.TeleportDest, objID int32)
	// NpcUpgrade 處理物品升級合成。
	NpcUpgrade(sess *net.Session, player *world.PlayerInfo, upg *data.ItemUpgrade)
	// ConsumeAdena 扣除玩家金幣並發送更新封包。
	ConsumeAdena(sess *net.Session, player *world.PlayerInfo, amount int32) bool
	// RepairWeapon 處理武器修理（扣費 + 修復耐久度）。
	RepairWeapon(sess *net.Session, player *world.PlayerInfo, weapon *world.InvItem, cost int32) bool
	// ConsumeItem 消耗背包物品（移除 + 發送更新 + 標記 dirty）。
	ConsumeItem(sess *net.Session, player *world.PlayerInfo, objectID int32, count int32) bool
	// Refine 火神精煉分解（移除裝備 + 給予結晶體）。
	Refine(sess *net.Session, player *world.PlayerInfo, inputs []RefineInput, crystalItemID int32, crystalCount int32) bool
	// FireSmithCraft 火神合成（消耗結晶體+契約+催化材料 → 給予成品）。
	// plusItemObjID/plusItemCount 為客戶端 SmithUI plus 槽拖入的火神之槌/淚 objID 與數量。
	FireSmithCraft(sess *net.Session, player *world.PlayerInfo, recipe *data.FireSmithRecipe, plusItemObjID int32, plusItemCount int32)
}

// ShopCnManager 處理天寶幣商城交易邏輯。由 system.ShopCnSystem 實作。
type ShopCnManager interface {
	// BuyCnItem 購買天寶幣商城物品（扣幣+給物品）。
	BuyCnItem(sess *net.Session, player *world.PlayerInfo, cnItem *data.ShopCnItem, buyCount, actualCount int32)
	// SellCnItem 回收物品換天寶幣（移除物品+給幣）。
	SellCnItem(sess *net.Session, player *world.PlayerInfo, item *world.InvItem, sellCount, recyclePrice int32)
}

// ItemCreateManager 處理統一給物品流程。由 system.ItemCreateSystem 實作。
type ItemCreateManager interface {
	// GiveItem 給玩家物品，處理堆疊、背包格數、負重與封包通知。
	GiveItem(sess *net.Session, player *world.PlayerInfo, itemID, count int32) (*world.InvItem, bool)
}

// PowerItemManager 處理強化物品購買邏輯。由 system.PowerItemSystem 實作。
type PowerItemManager interface {
	// BuyPowerItem 購買強化物品（扣金幣+給物品含屬性）。
	BuyPowerItem(sess *net.Session, player *world.PlayerInfo, pItem *data.PowerShopItem)
}

// SpellShopManager 處理魔法商店購買邏輯。由 system.SpellShopSystem 實作。
type SpellShopManager interface {
	// BuySpells 購買並學習魔法（扣金幣+學習技能+特效）。
	BuySpells(sess *net.Session, player *world.PlayerInfo, validSpells []*data.SkillInfo, totalCost int32)
}

// GMCommandManager 處理 GM 命令的角色狀態修改。由 system.GMCommandSystem 實作。
type GMCommandManager interface {
	// SetLevel 設定玩家等級（含經驗值、HP/MP 重算）。
	SetLevel(sess *net.Session, player *world.PlayerInfo, level int)
	// SetHP 設定玩家 HP（含死亡復活處理）。
	SetHP(sess *net.Session, player *world.PlayerInfo, hp int)
	// SetMP 設定玩家 MP。
	SetMP(sess *net.Session, player *world.PlayerInfo, mp int)
	// FullHeal 補滿 HP/MP（含死亡復活處理）。
	FullHeal(sess *net.Session, player *world.PlayerInfo)
	// SetStat 設定指定屬性值。
	SetStat(sess *net.Session, player *world.PlayerInfo, stat string, value int16)
	// GiveItem 給予物品。
	GiveItem(sess *net.Session, player *world.PlayerInfo, itemID, count int32, enchant int8)
	// GiveGold 給予金幣。
	GiveGold(sess *net.Session, player *world.PlayerInfo, amount int32)
	// AdjustLawful 以 signed delta 調整玩家正義值，並同步 S_Lawful。
	AdjustLawful(sess *net.Session, player *world.PlayerInfo, delta int32)
	// ApplyPoison GM 強制施加中毒（1=傷害毒、2=沉默毒/卡司特毒、3=麻痺毒延遲）。回傳是否成功（已中毒或未知類型回傳 false）。
	ApplyPoison(player *world.PlayerInfo, ptype byte) bool
	// BreakWeapon GM 強制將玩家當前裝備武器的耐久損壞值設為 amount（1-127）。回傳武器名稱與是否成功（無裝備武器回傳 false）。
	BreakWeapon(player *world.PlayerInfo, amount int8) (string, bool)
}

// PrivateShopManager 處理個人商店交易邏輯。由 system.PrivateShopSystem 實作。
type PrivateShopManager interface {
	// TransferItem 從來源玩家背包移動物品到目標玩家背包。
	TransferItem(from, to *world.PlayerInfo, item *world.InvItem, count int32)
	// TransferGold 轉移金幣。
	TransferGold(from, to *world.PlayerInfo, amount int32)
	// SetupShop 開設個人商店（設定出售/收購清單 + 廣播擺攤動作）。
	SetupShop(player *world.PlayerInfo, sellList []*world.PrivateShopSell, buyList []*world.PrivateShopBuy, shopChat []byte)
	// CloseShop 關閉個人商店（清除狀態 + 廣播取消動作）。
	CloseShop(player *world.PlayerInfo)
	// CancelShopNotTradable 因不可交易物品取消商店設置。
	CancelShopNotTradable(player *world.PlayerInfo)
	// ExecuteBuy 執行從個人商店購買物品（業務驗證 + 物品/金幣轉移 + 售完清理）。
	ExecuteBuy(buyer *world.PlayerInfo, shopPlayer *world.PlayerInfo, orders []ShopBuyOrder)
	// ExecuteSell 執行向個人商店出售物品（業務驗證 + 物品/金幣轉移 + 收購完成清理）。
	ExecuteSell(seller *world.PlayerInfo, shopPlayer *world.PlayerInfo, orders []ShopSellOrder)
}

// ShopBuyOrder 從個人商店購買的單筆訂單（封包解析結果）。
type ShopBuyOrder struct {
	Order int   // 商品索引
	Count int32 // 購買數量
}

// ShopSellOrder 向個人商店出售的單筆訂單（封包解析結果）。
type ShopSellOrder struct {
	ItemObjID int32 // 賣方物品 ObjectID
	Count     int32 // 出售數量
	Order     int   // 收購清單索引
}

// FishingManager 處理釣魚邏輯（開始/結束/tick）。由 system.FishingSystem 實作。
type FishingManager interface {
	// StartFishing 開始釣魚（設定狀態 + 廣播動作）。
	StartFishing(player *world.PlayerInfo, item *world.InvItem)
	// StopFishing 結束釣魚狀態。
	StopFishing(player *world.PlayerInfo, sendMsg bool)
	// Tick 每 tick 更新釣魚計時器。
	Tick(player *world.PlayerInfo)
}

// MapTimerManager 處理限時地圖計時邏輯。由 system.MapTimerSystem 實作。
type MapTimerManager interface {
	// OnEnterTimedMap 玩家進入限時地圖時呼叫。
	OnEnterTimedMap(player *world.PlayerInfo, mapID int16)
	// TickMapTimer 每秒遞減計時，回傳 true 表示時間到。
	TickMapTimer(player *world.PlayerInfo) bool
	// ResetAllMapTimers 重置玩家所有限時地圖時間。
	ResetAllMapTimers(player *world.PlayerInfo)
}

// InnManager 處理旅館租房/退租邏輯。由 system.InnSystem 實作。
type InnManager interface {
	// ReturnRoom 處理退租。
	ReturnRoom(sess *net.Session, player *world.PlayerInfo, npcObjID, npcID int32)
	// RentRoom 處理租房。
	RentRoom(sess *net.Session, player *world.PlayerInfo, npcObjID, npcID int32, amount int32)
}

// MarriageManager 處理結婚/離婚邏輯。由 system.MarriageSystem 實作。
type MarriageManager interface {
	// AcceptProposal 處理求婚接受。
	AcceptProposal(sess *net.Session, player *world.PlayerInfo, proposerID int32, accepted bool)
	// ConfirmDivorce 處理離婚確認。
	ConfirmDivorce(sess *net.Session, player *world.PlayerInfo, accepted bool)
}

// StatAllocManager 處理角色屬性配點邏輯。由 system.StatAllocSystem 實作。
type StatAllocManager interface {
	// AllocStat 分配一個屬性點。
	AllocStat(sess *net.Session, player *world.PlayerInfo, statName string)
}

// CharResetManager 處理角色重置（洗點）邏輯。由 system.CharResetSystem 實作。
type CharResetManager interface {
	// Start 啟動角色重置流程。
	Start(sess *net.Session, player *world.PlayerInfo)
	// ResetStage1 處理初始屬性選擇。
	ResetStage1(sess *net.Session, player *world.PlayerInfo, str, intel, wis, dex, con, cha int16)
	// ResetStage2 處理逐級升級。
	ResetStage2(sess *net.Session, player *world.PlayerInfo, type2 byte)
	// ResetStage2Finish 處理 stage2 完成時的最後屬性加點。
	ResetStage2Finish(sess *net.Session, player *world.PlayerInfo, lastAttr byte)
	// ResetStage3 處理萬能藥屬性覆寫。
	ResetStage3(sess *net.Session, player *world.PlayerInfo, str, intel, wis, dex, con, cha int16)
}

// QuestActionHandler 處理任務 NPC 動作邏輯（驗證/消耗/獎勵/步驟推進）。由 system.QuestSystem 實作。
type QuestActionHandler interface {
	// ExecuteQuestAction 執行任務動作（驗證條件 → 消耗道具 → 給予獎勵 → 推進步驟）。
	ExecuteQuestAction(sess *net.Session, player *world.PlayerInfo, objID int32, npcID int32, action string) bool
}

// CastleManager 處理城堡管理邏輯（稅率/寶庫/攻城戰排程）。由 system.CastleSystem 實作。
type CastleManager interface {
	// GetCastle 取得城堡運行時狀態。
	GetCastle(castleID int32) *CastleInfo
	// GetCastleByOwnerClan 依城主公會 ID 取得城堡（0=無城堡）。
	GetCastleByOwnerClan(clanID int32) *CastleInfo
	// SetTaxRate 設定城堡稅率（10-50）。
	SetTaxRate(sess *net.Session, player *world.PlayerInfo, castleID int32, rate int32)
	// Deposit 存入金幣到城堡寶庫。
	Deposit(sess *net.Session, player *world.PlayerInfo, castleID int32, amount int32)
	// Withdraw 從城堡寶庫領出金幣。
	Withdraw(sess *net.Session, player *world.PlayerInfo, castleID int32, amount int32)
	// GetTaxRate 取得城堡當前稅率（緩存值）。
	GetTaxRate(castleID int32) int32
	// GetCastleIDByNpcLocation 依 NPC 座標查詢所屬城堡 ID。
	GetCastleIDByNpcLocation(x, y int32, mapID int16) int32
	// IsWarNow 指定城堡是否在攻城戰中。
	IsWarNow(castleID int32) bool
	// IsAnyWarNow 是否有任何城堡在攻城戰中。
	IsAnyWarNow() bool
	// CheckInWarArea 檢查座標是否在攻城戰區域中。
	CheckInWarArea(castleID int32, x, y int32, mapID int16) bool
	// TickWar 攻城戰排程 tick（由主迴圈每 tick 呼叫）。
	TickWar()
	// AddPublicMoney 增加城堡寶庫金額（用於稅收自動存入）。
	AddPublicMoney(castleID int32, amount int64)
	// TransferCastle 轉移城堡主權（攻城勝利時呼叫）。
	TransferCastle(castleID int32, newClanID int32)
	// OnTowerDeath 守護塔被摧毀時呼叫：在塔座標生成王冠。
	OnTowerDeath(npc *world.NpcInfo)
	// HandleCrownClick 玩家點擊王冠：城堡主權轉移。
	HandleCrownClick(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo)
	// CanDamageTower 檢查是否可以攻擊守護塔（必須在攻城戰中且宣戰方）。
	CanDamageTower(player *world.PlayerInfo, npc *world.NpcInfo) bool
	// CanDamageCatapult 檢查是否可以攻擊投石車（必須在攻城戰中且宣戰方）。
	CanDamageCatapult(player *world.PlayerInfo, npc *world.NpcInfo) bool
	// SpawnWarFlags 攻城戰開始時生成戰爭旗。
	SpawnWarFlags(castleID int32)
	// ClearWarFlags 攻城戰結束時清除戰爭旗。
	ClearWarFlags(castleID int32)
	// SpawnCatapults 生成城堡投石車。
	SpawnCatapults(castleID int32)
	// ClearCatapults 清除城堡投石車。
	ClearCatapults(castleID int32)
	// HandleCatapultAction 投石車砲彈發射。
	HandleCatapultAction(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, action string)
	// IsCatapultAttacker 判斷投石車是否為攻擊方。
	IsCatapultAttacker(npcID int32) bool
}

// CastleInfo 城堡運行時狀態。
type CastleInfo struct {
	CastleID    int32
	Name        string
	TaxRate     int32
	PublicMoney int64
	WarTime     time.Time
	OwnerClanID int32
	IsWar       bool
}

// WarManager 處理戰爭邏輯（宣戰/投降/休戰/攻城勝利）。由 system.WarSystem 實作。
type WarManager interface {
	// DeclareWar 宣戰。
	DeclareWar(sess *net.Session, player *world.PlayerInfo, targetClanName string)
	// SurrenderWar 投降。
	SurrenderWar(sess *net.Session, player *world.PlayerInfo, targetClanName string)
	// CeaseWar 休戰。
	CeaseWar(sess *net.Session, player *world.PlayerInfo, targetClanName string)
	// WinCastleWar 攻城勝利（王冠被取得時呼叫）。
	WinCastleWar(winnerClanName string, castleID int32)
	// CeaseCastleWar 攻城戰時間到（防禦方勝利）。
	CeaseCastleWar(castleID int32)
	// IsWar 兩個公會是否在戰爭中。
	IsWar(clan1, clan2 string) bool
	// IsClanInWar 公會是否在任何戰爭中。
	IsClanInWar(clanName string) bool
	// GetActiveWars 取得所有進行中的戰爭。
	GetActiveWars() []*ActiveWar
	// CheckCastleWar 登入時通知攻城戰狀態。
	CheckCastleWar(sess *net.Session)
	// AnswerSimWar 對方盟主回覆模擬戰的宣戰、投降、休戰（C_Attr 217／221／222）。
	AnswerSimWar(player *world.PlayerInfo, msg uint16, requesterID int32, accepted bool)
}

// ActiveWar 進行中的戰爭狀態。
type ActiveWar struct {
	WarType     int // 1=攻城, 2=模擬戰, 3=血盟決鬥
	DefenceClan string
	AttackClans map[string]bool
	CastleID    int32
	StartTime   time.Time
}

// TrapTriggerer 處理陷阱觸發邏輯（傷害/治療/中毒/技能/傳送）。由 system.TrapSystem 實作。
type TrapTriggerer interface {
	// TriggerTraps 處理玩家踩到陷阱的所有遊戲邏輯。
	TriggerTraps(sess *net.Session, player *world.PlayerInfo, traps []*world.TrapInstance)
	// DetectTraps 處理 DETECTION / COUNTER_DETECTION 的畫面內陷阱偵測。
	DetectTraps(sess *net.Session, player *world.PlayerInfo)
}
