package system

import (
	"slices"
	"time"

	"github.com/l1jgo/server/internal/combat"
	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

const (
	disintegrateLawful = 500 // 施放究極光裂術要的正義值
	msgNeedAlignment   = 352 // 若要使用這個法術，屬性必須成為 %0。
)

// 技能相關訊息 ID
const (
	skillMsgNotEnoughMP uint16 = 278 // "因魔力不足而無法使用魔法。"
	skillMsgNotEnoughHP uint16 = 279 // "因體力不足而無法使用魔法。"
	skillMsgCastFail    uint16 = 280 // "施展魔法失敗。"
)

// calcMagicLevel 計算職業魔法等級（見 combat.MagicLevel）。
func calcMagicLevel(classType, level int) int { return combat.MagicLevel(classType, level) }

// calcMagicBonusLikeJava 對齊 Java L1Character.getMagicBonus()。
func calcMagicBonusLikeJava(intel int) int {
	switch {
	case intel <= 5:
		return -2
	case intel <= 8:
		return -1
	case intel <= 11:
		return 0
	case intel <= 14:
		return 1
	case intel <= 17:
		return 2
	case intel <= 24:
		return intel - 15
	case intel <= 35:
		return 10
	case intel <= 42:
		return 11
	case intel <= 49:
		return 12
	default:
		return 13
	}
}

// calcPlayerTrueSPLikeJava 對齊 Java getTrueSp(): getMagicLevel() + getMagicBonus()。
func calcPlayerTrueSPLikeJava(player *world.PlayerInfo) int {
	if player == nil {
		return 0
	}
	return calcMagicLevel(int(player.ClassType), int(player.Level)) + calcMagicBonusLikeJava(int(player.Intel))
}

// calcPlayerSPLikeJava 對齊 Java getSp() 的主要路徑：true SP + 裝備/buff 額外 SP。
func calcPlayerSPLikeJava(player *world.PlayerInfo) int {
	if player == nil {
		return 0
	}
	return calcPlayerTrueSPLikeJava(player) + int(player.SP)
}

func calcPlayerBaseIntLikeJava(player *world.PlayerInfo) int {
	if player == nil {
		return 0
	}
	base := int(player.Intel) - player.EquipBonuses.AddInt
	for _, buff := range player.ActiveBuffs {
		if buff == nil {
			continue
		}
		base -= int(buff.DeltaIntel)
	}
	if base < 0 {
		return 0
	}
	return base
}

// SkillSystem processes queued skill requests in Phase 2.
// 管理技能執行、buff 套用/到期、NPC debuff。
type SkillSystem struct {
	deps                    *handler.Deps
	requests                []handler.SkillRequest
	suppressCastFailMessage bool
	braveAvatarElapsed      time.Duration
}

// NewSkillSystem 建立 SkillSystem。
func NewSkillSystem(deps *handler.Deps) *SkillSystem {
	return &SkillSystem{deps: deps}
}

func (s *SkillSystem) sendCastFail(sess *net.Session) {
	if s != nil && s.suppressCastFailMessage {
		return
	}
	handler.SendServerMessage(sess, skillMsgCastFail)
}

// Phase 回傳系統執行階段。
func (s *SkillSystem) Phase() coresys.Phase { return coresys.PhaseUpdate }

// QueueSkill implements handler.SkillManager.
func (s *SkillSystem) QueueSkill(req handler.SkillRequest) {
	s.requests = append(s.requests, req)
}

// Update 處理所有排隊的技能請求。
func (s *SkillSystem) Update(dt time.Duration) {
	s.braveAvatarElapsed += dt
	if s.braveAvatarElapsed >= braveAvatarInterval {
		s.braveAvatarElapsed = 0
		s.updateBraveAvatarAura()
	}
	for _, req := range s.requests {
		s.processSkill(req)
	}
	s.requests = s.requests[:0]
}

// CancelAllBuffs implements handler.SkillManager.
func (s *SkillSystem) CancelAllBuffs(target *world.PlayerInfo) {
	s.cancelAllBuffs(target)
}

// ClearAllBuffsOnDeath implements handler.SkillManager — 死亡時清除所有 buff（含不可取消的），只保留龍之血痕。
func (s *SkillSystem) ClearAllBuffsOnDeath(target *world.PlayerInfo) {
	if target.ActiveBuffs == nil {
		return
	}
	for skillID, buff := range target.ActiveBuffs {
		switch skillID {
		case bloodstainAntharas, bloodstainFafurion, handler.SkillStatusChatBan:
			continue // 死亡洗不掉，否則馬上能再進副本或說話
		}
		s.revertBuffStats(target, buff)
		delete(target.ActiveBuffs, skillID)
		s.cancelBuffIcon(target, skillID)

		if skillID == handler.SkillShapeChange && s.deps.Polymorph != nil {
			s.deps.Polymorph.UndoPoly(target)
		}
		if buff.SetMoveSpeed > 0 {
			target.MoveSpeed = 0
			target.HasteTicks = 0
			s.sendSpeedToAll(target, 0, 0)
		}
		if buff.SetBraveSpeed > 0 {
			target.BraveSpeed = 0
			s.sendBraveToAll(target, 0, 0)
		}
	}
	handler.SendPlayerStatus(target.Session, target)
}

// GMClearAllStatuses implements handler.SkillManager — GM 強制清除所有狀態：
// 全部 buff（含不可取消的覺醒類）+ 中毒 + 詛咒 + 控制狀態旗標 + 完整客戶端通知。
// 比 ClearAllBuffsOnDeath 完整：後者僅供死亡使用，依賴死亡封包覆蓋畫面狀態，
// 因此沒送凍結/麻痺/隱身解除封包；GM 清 buff 沒有死亡封包做收尾，必須自行通知客戶端。
func (s *SkillSystem) GMClearAllStatuses(target *world.PlayerInfo) {
	needFreezeRemove := false
	needStunRemove := false
	needParalysisRemove := false
	needSleepRemove := false
	needBindRemove := false
	needInvisRemove := false

	if target.ActiveBuffs != nil {
		// 先快照 key 避免 range-while-mutating 的隱晦行為
		ids := make([]int32, 0, len(target.ActiveBuffs))
		for id := range target.ActiveBuffs {
			ids = append(ids, id)
		}
		for _, skillID := range ids {
			buff, ok := target.ActiveBuffs[skillID]
			if !ok {
				continue
			}
			s.revertBuffStats(target, buff)
			delete(target.ActiveBuffs, skillID)
			s.cancelBuffIcon(target, skillID)

			if skillID == handler.SkillShapeChange && s.deps.Polymorph != nil {
				s.deps.Polymorph.UndoPoly(target)
			}
			if buff.SetMoveSpeed > 0 {
				target.MoveSpeed = 0
				target.HasteTicks = 0
				s.sendSpeedToAll(target, 0, 0)
			}
			if buff.SetBraveSpeed > 0 {
				target.BraveSpeed = 0
				s.sendBraveToAll(target, 0, 0)
			}

			if buff.SetParalyzed {
				switch skillID {
				case 87, 208:
					needStunRemove = true
				case 157, 50, 80, 30:
					needFreezeRemove = true
				case 192, statusFetter:
					needBindRemove = true
				default:
					needParalysisRemove = true
				}
			}
			if buff.SetSleeped {
				needSleepRemove = true
			}
			if buff.SetInvisible {
				needInvisRemove = true
			}
		}
	}

	// 雜項計時器歸零
	target.HasteTicks = 0
	target.BraveTicks = 0
	if target.WisdomTicks > 0 {
		target.WisdomTicks = 0
		target.SP -= target.WisdomSP
		target.WisdomSP = 0
	}

	// 客戶端控制狀態解除通知
	if needFreezeRemove {
		handler.SendParalysis(target.Session, handler.FreezeRemove)
		broadcastPlayerPoison(target, 0, s.deps)
	}
	if needStunRemove {
		handler.SendParalysis(target.Session, handler.StunRemove)
	}
	if needParalysisRemove {
		handler.SendParalysis(target.Session, handler.ParalysisRemove)
	}
	if needSleepRemove {
		handler.SendParalysis(target.Session, handler.SleepRemove)
	}
	if needBindRemove {
		handler.SendParalysis(target.Session, handler.BindRemove)
	}
	if needInvisRemove {
		handler.SendInvisible(target.Session, target.CharID, false)
		s.sendPlayerReappearToVisible(target)
	}

	// 中毒/詛咒（獨立於 ActiveBuffs 的系統）
	CurePoison(target, s.deps)
	CureCurseParalysis(target, s.deps)

	// 殘留旗標兜底（若上述邏輯漏掉某種來源）
	target.AbsoluteBarrier = false
	target.Silenced = false
	if !shouldStayParalyzed(target, false, false) {
		target.Paralyzed = false
	}

	handler.SendPlayerStatus(target.Session, target)
}

// RemoveBuffAndRevert implements handler.SkillManager.
func (s *SkillSystem) RemoveBuffAndRevert(target *world.PlayerInfo, skillID int32) {
	s.removeBuffAndRevert(target, skillID)
}

func (s *SkillSystem) sendYiweiPostCastStatusRefresh(targets ...*world.PlayerInfo) {
	for _, target := range targets {
		if target == nil || target.Session == nil {
			continue
		}
		handler.SendMagicStatus(target.Session, byte(calcPlayerSPLikeJava(target)), uint16(target.MR))
		handler.SendPlayerStatus(target.Session, target)
		handler.SendUpdateER(target.Session, int16(playerER(target)))
	}
}

// TickPlayerBuffs implements handler.SkillManager.
func (s *SkillSystem) TickPlayerBuffs(p *world.PlayerInfo) {
	s.tickPlayerBuffs(p)
}

// ========================================================================
//  技能處理主流程
// ========================================================================

// processSkill 驗證並執行技能請求。由 Update() 在 Phase 2 呼叫。
func (s *SkillSystem) processSkill(req handler.SkillRequest) {
	skillID := req.SkillID
	targetID := s.resolveSkillRequestTargetID(req)
	player := s.deps.World.GetBySession(req.SessionID)
	if player == nil || player.Dead {
		return
	}
	sess := player.Session

	skill := s.deps.Skills.Get(skillID)
	if skill == nil {
		s.failTeleportSkill(sess, skillID)
		s.deps.Log.Debug("unknown skill", zap.Int32("skill_id", skillID))
		return
	}

	s.deps.Log.Debug("C_UseSpell",
		zap.String("player", player.Name),
		zap.Int32("skill_id", skillID),
		zap.String("skill", skill.Name),
		zap.String("target_type", skill.Target),
		zap.Int32("target", targetID),
		zap.Int32("target_x", req.TargetX),
		zap.Int32("target_y", req.TargetY),
		zap.Int32("bookmark_id", req.BookmarkID),
		zap.Int32("summon_id", req.SummonID),
		zap.String("target_name", req.TargetName),
	)

	// --- 驗證 ---

	// Java C_UseSkill 先檢查變形是否可施法，再判斷隱身技能限制。
	if player.PolyID != 0 && s.deps.Polys != nil {
		poly := s.deps.Polys.GetByID(player.PolyID)
		if poly != nil && !poly.CanUseSkill {
			handler.SendServerMessage(sess, 285) // 此狀態下不能使用魔法
			s.failTeleportSkill(sess, skillID)
			return
		}
	}

	// Java C_UseSkill 會先以不可施法狀態回覆 285，再判斷隱身技能限制。
	if player.Paralyzed || player.Sleeped || (player.Silenced && !isCastableWhileSilenced(skillID)) {
		handler.SendServerMessage(sess, 285)
		s.failTeleportSkill(sess, skillID)
		return
	}

	if player.Invisible && skillID == 87 {
		handler.SendServerMessage(sess, 1003)
		return
	}

	// 隱身術、暗隱術生效時只能施放 Java CAST_WITH_INVIS 名單內的技能，其餘直接中止
	// （Java L1SkillUse.checkUseSkill）。原本 Go 會自動解除隱身再施法。
	if handler.IsSkillInvisible(player) && !castWithInvisLikeJava[skillID] {
		return
	}

	// 檢查是否已學會此法術
	if !s.playerKnowsSpell(player, skillID) {
		return
	}

	if skillID == 77 && player.Lawful < disintegrateLawful { // 究極光裂術
		handler.SendServerMessageArgs(sess, msgNeedAlignment, "$967")
		return
	}

	// 覺醒中只能施放同一個覺醒（瓦拉卡斯另可用岩漿噴吐與岩漿之箭），Java L1SkillUse.checkUseSkill 訊息 1385
	if awakenBlocksSkill(player, skillID) {
		handler.SendServerMessage(sess, msgAwakenBlocked)
		return
	}

	// 全域施法冷卻
	now := time.Now()
	if now.Before(player.SkillDelayUntil) {
		s.failTeleportSkill(sess, skillID)
		return
	}

	// 絕對屏障：合法施法時自動解除（Java: C_UseSkill 在合法性檢查後解除）
	if player.AbsoluteBarrier {
		s.cancelAbsoluteBarrier(player)
	}
	s.removeBuffAndRevert(player, 32)

	// HP 消耗檢查
	if skillID == 108 && player.HP <= 100 {
		handler.SendServerMessage(sess, skillMsgNotEnoughHP)
		s.failTeleportSkill(sess, skillID)
		return
	}
	if skill.HpConsume > 0 && player.HP <= int32(skill.HpConsume) {
		handler.SendServerMessage(sess, skillMsgNotEnoughHP)
		s.failTeleportSkill(sess, skillID)
		return
	}

	// MP 消耗檢查
	mpConsume := adjustedSkillMPConsume(player, skill)
	if mpConsume > 0 && player.MP < int32(mpConsume) {
		handler.SendServerMessage(sess, skillMsgNotEnoughMP)
		s.failTeleportSkill(sess, skillID)
		return
	}

	if skillID == 147 && player.ElfAttr == 0 {
		s.sendCastFail(sess)
		s.failTeleportSkill(sess, skillID)
		return
	}

	// --- 材料消耗檢查（Java: isItemConsume）---
	if skill.ItemConsumeID > 0 && skill.ItemConsumeCount > 0 {
		needItemID := int32(skill.ItemConsumeID)
		slot := player.Inv.FindByItemID(needItemID)
		if slot == nil || slot.Count < int32(skill.ItemConsumeCount) {
			haveCount := int32(0)
			if slot != nil {
				haveCount = slot.Count
			}
			var invIDs []int32
			for i, it := range player.Inv.Items {
				if i >= 10 {
					break
				}
				invIDs = append(invIDs, it.ItemID)
			}
			s.deps.Log.Warn("skill blocked: insufficient materials",
				zap.Int32("skill_id", skillID),
				zap.String("skill_name", skill.Name),
				zap.Int32("need_item_id", needItemID),
				zap.Int("need_count", skill.ItemConsumeCount),
				zap.Bool("slot_found", slot != nil),
				zap.Int32("have_count", haveCount),
				zap.Int("inv_size", player.Inv.Size()),
				zap.Int32s("inv_first10", invIDs))
			handler.SendServerMessage(sess, 299) // 施放魔法所需材料不足。
			s.failTeleportSkill(sess, skillID)
			return
		}
	}

	// --- 傳送技能：在消耗 MP 前特殊路由 ---
	if skillID == 87 && s.shockStunInvalidTargetBeforeConsume(player, skill, targetID) {
		return
	}

	if skillID == 5 || skillID == 69 {
		// Owner: skill_teleport.go
		s.executeTeleportSpell(sess, player, skill, req.BookmarkID)
		return
	}

	// 131 TELEPORT_TO_MATHER：3.80C 路徑只保留 4000(束縛) / 192(奪命之雷) 與
	// `pc.getMap().isEscapable()` 檢查；225-230 戰士技能屬後續版本，不套入此目標版本。
	// 在 MP 消耗前返回（與 skill 5/69 模式一致）。
	if skillID == 131 && s.teleportToMatherBlockedBeforeConsume(sess, player) {
		return
	}

	// 132 TRIPLE_ARROW：Java `TRIPLE_ARROW.start()` 第 32-33 行 `getCurrentWeapon() != 20 → return 0`
	// 嚴格要求裝備弓（visual byte = 20）；不裝備時整段 skipped。在 MP 消耗前返回（Go pre-consume 模式）。
	if skillID == 132 && player.CurrentWeapon != 20 {
		return
	}

	// --- 召喚技能：委派 SummonSystem（資源消耗在內部驗證後處理）---
	if s.deps.Summon != nil {
		switch skillID {
		case 51:
			s.deps.Summon.ExecuteSummonMonster(sess, player, skill, req.SummonID)
			return
		case 154, 162:
			s.deps.Summon.ExecuteElementalSummon(sess, player, skill)
			return
		case 36:
			s.deps.Summon.ExecuteTamingMonster(sess, player, skill, targetID)
			return
		case 41:
			s.deps.Summon.ExecuteCreateZombie(sess, player, skill, targetID)
			return
		case 145:
			s.deps.Summon.ExecuteReturnToNature(sess, player, skill, targetID)
			return
		}
	}

	// --- 血盟目標技能：Java 以角色名稱找線上玩家，可跨地圖，不走一般目標距離檢查 ---
	switch skillID {
	case 116, 118:
		// Owner: skill_clan.go
		s.executeClanTargetSkill(sess, player, skill, targetID, req.TargetName, true)
		return
	}

	// --- 技能專屬前置驗證（Java C_UseSkill 行為，需在資源消耗前執行）---
	// --- 消耗資源（MP、HP、材料）---
	if isGroundTargetSkill(skillID) {
		if isCubeSkill(skillID) && s.hasNearbySameCube(player, skillID) {
			handler.SendServerMessage(sess, 1412)
			return
		}
		s.consumeSkillResources(sess, player, skill)
		// Owner: skill_ground_effect.go
		s.executeGroundTargetSkill(sess, player, skill, req.TargetX, req.TargetY)
		return
	}

	s.chargeLawful(player, skill)
	if skillID != skillFinalBurn {
		if mpConsume > 0 {
			player.MP -= int32(mpConsume)
			sendMpUpdate(sess, player)
		}
		if skill.HpConsume > 0 {
			player.HP -= int32(skill.HpConsume)
			sendHpUpdate(sess, player)
		}
		if skill.ItemConsumeID > 0 && skill.ItemConsumeCount > 0 {
			slot := player.Inv.FindByItemID(int32(skill.ItemConsumeID))
			if slot != nil {
				removed := player.Inv.RemoveItem(slot.ObjectID, int32(skill.ItemConsumeCount))
				if removed {
					handler.SendRemoveInventoryItem(sess, slot.ObjectID)
				} else {
					handler.SendItemCountUpdate(sess, slot)
				}
				handler.SendWeightUpdate(sess, player)
			}
		}
	}

	// --- 設定全域冷卻 ---
	delay := skill.ReuseDelay
	if delay <= 0 {
		delay = 1000
	}
	player.SkillDelayUntil = now.Add(time.Duration(delay) * time.Millisecond)

	// --- 復活技能：特殊路由 ---
	if s.isResurrectionSkill(skill) {
		s.executeResurrection(sess, player, skill, targetID)
		return
	}

	// --- 物品強化技能：targetID = 背包物品 ObjectID ---
	// Java: 這些技能將 target_id 解釋為物品 ObjectID，不是角色/NPC ID
	switch skillID {
	case 21: // BLESSED_ARMOR（鎧甲護持）— 鎧甲 AC-3
		s.executeArmorEnchant(sess, player, skill, targetID)
		return
	case 48:
		s.executeBlessWeaponEnchant(sess, player, skill, targetID)
		return
	case 12, 107: // ENCHANT_WEAPON / SHADOW_FANG：武器附魔
		s.executeTargetedWeaponEnchant(sess, player, skill, targetID)
		return
	case 73: // CREATE_MAGICAL_WEAPON（創造魔法武器）— 武器強化 +1
		s.executeCreateMagicalWeapon(sess, player, skill, targetID)
		return
	case 100: // BRING_STONE（提煉魔石）— 魔石升級鏈
		s.executeBringStone(sess, player, skill, targetID)
		return
	case awakenAntharas, awakenFafurion, awakenValakas: // 龍騎士覺醒（Java L1Awake）
		s.castAwaken(sess, player, skill)
		return
	}

	// --- 依目標類型執行 ---
	switch skill.Target {
	case "attack":
		// Owner: skill_damage.go
		s.executeAttackSkill(sess, player, skill, targetID)
		if skillID == skillFinalBurn {
			s.consumeFinalBurnResources(sess, player)
		}
	case "buff":
		// Owner: skill_buff.go
		s.executeBuffSkill(sess, player, skill, targetID, req.Text)
	default:
		// Owner: skill_self.go
		s.executeSelfSkill(sess, player, skill)
	}
}

// adjustedSkillMPConsume 是玩家施法實際要用掉的魔力（l1j-tw L1SkillUse.isHPMPConsume）。
func adjustedSkillMPConsume(player *world.PlayerInfo, skill *data.SkillInfo) int {
	if skill == nil || skill.MpConsume <= 0 {
		return 0
	}
	mp := skill.MpConsume
	if player == nil {
		return mp
	}
	mp -= intelMPSaving(int(player.Intel), skill.SkillID, mp)
	for _, helm := range spellHelms {
		if !slices.Contains(helm.skills, skill.SkillID) || !playerHasEquippedItem(player, helm.itemID) {
			continue
		}
		if helm.cost > 0 {
			mp = helm.cost
		} else {
			mp /= 2
		}
		break
	}
	return max(1, mp-player.InitBonus.MPSaving)
}

// spellHelms 是讓特定魔法少用魔力的頭盔；cost 是固定的消耗，0 代表減半。一次只算一頂。
var spellHelms = []struct {
	itemID int32
	skills []int32
	cost   int
}{
	{itemID: 20013, skills: []int32{26, 43}},     // 敏捷魔法頭盔：通暢氣脈術、加速術
	{itemID: 20014, skills: []int32{1, 19}},      // 治癒魔法頭盔：初級、中級治癒術
	{itemID: 20015, skills: []int32{12, 13, 42}}, // 力量魔法頭盔：擬似魔法武器、無所遁形術、體魄強健術
	{itemID: 20008, skills: []int32{43}},         // 小型風之頭盔
	{itemID: 20023, skills: []int32{43}, cost: 25},
	{itemID: 20023, skills: []int32{54}}, // 風之頭盔：強力加速術
}

// spellTiers 是第 2～8 級法師魔法開始的前一個編號；智力 13 起依序各少用 1 點魔力。
var spellTiers = []int32{8, 16, 23, 32, 40, 48, 56}

const (
	lastWizardSpell  = 80
	firstKnightSkill = skillShockStun
	lastKnightSkill  = 91
	savingIntel      = 12 // 智力超過這個值才少用魔力
)

// intelMPSaving 是智力讓法師魔法與騎士技能少用的魔力。
func intelMPSaving(intel int, skillID int32, cost int) (saving int) {
	extra := intel - savingIntel
	if extra <= 0 {
		return 0
	}
	if skillID <= lastWizardSpell {
		for i, tier := range spellTiers {
			if extra > i && skillID > tier {
				saving++
			}
		}
		return saving
	}
	if skillID < firstKnightSkill || skillID > lastKnightSkill {
		return 0
	}
	if extra <= 5 {
		return extra
	}
	saving = 5
	if cost-saving > 1 { // 智力 18、20、23、27…各再少 1
		for need, step := 1, 2; need <= extra-5; need, step = need+step, step+1 {
			saving++
		}
	}
	return saving
}

func playerHasEquippedItem(player *world.PlayerInfo, itemID int32) bool {
	if player == nil || player.Inv == nil {
		return false
	}
	for _, item := range player.Inv.Items {
		if item != nil && item.ItemID == itemID && item.Equipped {
			return true
		}
	}
	return false
}

func (s *SkillSystem) failTeleportSkill(sess *net.Session, skillID int32) {
	switch skillID {
	case 5, 69, 131:
		handler.SendParalysis(sess, handler.TeleportUnlock)
	}
}

func (s *SkillSystem) resolveSkillRequestTargetID(req handler.SkillRequest) int32 {
	if req.TargetID != 0 || req.TargetName == "" || s.deps == nil || s.deps.World == nil {
		return req.TargetID
	}
	target := s.deps.World.GetByName(req.TargetName)
	if target == nil {
		return 0
	}
	return target.CharID
}

func isCastableWhileSilenced(skillID int32) bool {
	switch skillID {
	case 87, 88, 89, 90, 91, 187:
		return true
	default:
		return false
	}
}

// consumeSkillResources 扣除 MP/HP/材料並設定冷卻。
func (s *SkillSystem) consumeSkillResources(sess *net.Session, player *world.PlayerInfo, skill *data.SkillInfo) {
	if cost := adjustedSkillMPConsume(player, skill); cost > 0 {
		player.MP -= int32(cost)
		sendMpUpdate(sess, player)
	}
	if skill.HpConsume > 0 {
		player.HP -= int32(skill.HpConsume)
		sendHpUpdate(sess, player)
	}
	s.chargeLawful(player, skill)
	if skill.ItemConsumeID > 0 && skill.ItemConsumeCount > 0 {
		slot := player.Inv.FindByItemID(int32(skill.ItemConsumeID))
		if slot != nil {
			removed := player.Inv.RemoveItem(slot.ObjectID, int32(skill.ItemConsumeCount))
			if removed {
				handler.SendRemoveInventoryItem(sess, slot.ObjectID)
			} else {
				handler.SendItemCountUpdate(sess, slot)
			}
			handler.SendWeightUpdate(sess, player)
		}
	}
	delay := skill.ReuseDelay
	if delay <= 0 {
		delay = 1000
	}
	player.SkillDelayUntil = time.Now().Add(time.Duration(delay) * time.Millisecond)
}

// chargeLawful 施展黑魔法等技能會改變正義值（l1j-tw L1SkillUse.useConsume）；用卷軸施法不算。
func (s *SkillSystem) chargeLawful(player *world.PlayerInfo, skill *data.SkillInfo) {
	const limit = 32767
	next := max(-limit, min(limit, player.Lawful+int32(skill.Lawful)))
	if skill.Lawful == 0 || next == player.Lawful {
		return
	}
	player.Lawful = next
	player.Dirty = true

	data := handler.BuildLawful(player.CharID, next)
	player.Session.Send(data)
	handler.BroadcastToPlayers(s.deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, player.SessionID, player.ShowID), data)
}

func (s *SkillSystem) consumeFinalBurnResources(sess *net.Session, player *world.PlayerInfo) {
	if player.HP != 100 {
		player.HP = 100
		sendHpUpdate(sess, player)
	}
	if player.MP != 1 {
		player.MP = 1
		sendMpUpdate(sess, player)
	}
}

// ========================================================================
//  工具函式
// ========================================================================

// playerKnowsSpell 檢查玩家是否已學會指定法術。
func (s *SkillSystem) playerKnowsSpell(player *world.PlayerInfo, skillID int32) bool {
	for _, sid := range player.KnownSpells {
		if sid == skillID {
			return true
		}
	}
	return false
}

// chebyshevDist 計算兩點間的切比雪夫距離。
func chebyshevDist(x1, y1, x2, y2 int32) int32 {
	dx := x1 - x2
	dy := y1 - y2
	if dx < 0 {
		dx = -dx
	}
	if dy < 0 {
		dy = -dy
	}
	if dy > dx {
		return dy
	}
	return dx
}

// castWithInvisLikeJava 是隱身中仍可施放的技能（Java L1SkillUse.CAST_WITH_INVIS）。
var castWithInvisLikeJava = func() map[int32]bool {
	ids := []int32{
		1, 2, 3, 5, 8, 9, 12, 13, 14, 19, 21, 26, 31, 32, 35, 37, 42, 43, 44, 48, 49, 52, 54, 55, 57, 60, 61, 63, 67, 68, 69, 72, 73, 75, 78, 79,
		88, 89, 90, 91, 97, 98, 99, 100, 101, 102, 104, 105, 106, 107, 109, 110, 111, 113, 114,
		115, 116, 117, 118, 129, 130, 131, 133, 134, 137, 138, 146, 147, 148, 149, 150, 151, 155, 156, 158, 159, 163, 164, 165, 166, 168, 169,
		170, 171, 175, 176, 181, 185, 190, 195, 201, 204,
		209, 211, 214, 216, 219,
	}
	m := make(map[int32]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m
}()
