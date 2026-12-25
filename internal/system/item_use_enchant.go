package system

import (
	"cmp"
	"fmt"
	"strconv"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// ---------- 衝裝卷軸 ----------

// EnchantItem 處理武器/防具衝裝卷軸使用。
// C_USE_ITEM 接續資料: [D targetObjectID]
// Java ref: Enchant.java — scrollOfEnchantWeapon / scrollOfEnchantArmor
func (s *ItemUseSystem) EnchantItem(sess *net.Session, r *packet.Reader, player *world.PlayerInfo, scroll *world.InvItem, scrollInfo *data.ItemInfo) {
	targetObjID := r.ReadD()

	target := player.Inv.FindByObjectID(targetObjID)
	if target == nil {
		return
	}

	targetInfo := s.deps.Items.Get(target.ItemID)
	if targetInfo == nil {
		return
	}

	// 封印物品不可衝裝 (Java: getBless() >= 128)
	if target.Bless >= 128 {
		handler.SendServerMessage(sess, 79) // "沒有任何事情發生。"
		return
	}

	if scroll.ItemID == destroyArmorScroll {
		s.destroyArmor(sess, player, scroll, target, targetInfo)
		return
	}
	if (scroll.ItemID == trialWeaponScroll) != isTrialWeapon(target.ItemID) { // 試煉卷軸只能用在試煉之劍，試煉之劍也只能用它
		handler.SendServerMessage(sess, msgNothingHappened)
		return
	}

	// 屬性卷軸、象牙塔卷軸各有流程；象牙塔裝備不能用一般卷軸
	if s.specialEnchant(sess, player, scroll, target, targetInfo) {
		return
	}

	// 驗證卷軸對應正確類別
	if scrollInfo.UseType == "dai" && targetInfo.Category != data.CategoryWeapon {
		return
	}
	if scrollInfo.UseType == "zel" && targetInfo.Category != data.CategoryArmor {
		return
	}
	if targetInfo.SafeEnchant < 0 { // 不能強化的裝備，不消耗卷軸（Java: safe_enchant < 0）
		handler.SendServerMessage(sess, msgNothingHappened)
		return
	}

	// Lua 衝裝分類
	category := 1 // weapon
	if targetInfo.Category == data.CategoryArmor {
		category = 2
	}

	// 呼叫 Lua 衝裝公式
	result := s.deps.Scripting.CalcEnchant(scripting.EnchantContext{
		ScrollBless:  enchantScrollBless(scroll.ItemID, int(scroll.Bless)),
		EnchantLvl:   int(target.EnchantLvl),
		SafeEnchant:  targetInfo.SafeEnchant,
		Category:     category,
		WeaponChance: s.deps.Config.Enchant.WeaponChance,
		ArmorChance:  s.deps.Config.Enchant.ArmorChance,
	})

	// 消耗卷軸
	scrollRemoved := player.Inv.RemoveItem(scroll.ObjectID, 1)
	if scrollRemoved {
		handler.SendRemoveInventoryItem(sess, scroll.ObjectID)
	} else {
		handler.SendItemCountUpdate(sess, scroll)
	}
	handler.SendWeightUpdate(sess, player)

	// 光色: $245=藍(武器), $252=銀(防具), $246=黑(詛咒)
	lightColor := "$245"
	if targetInfo.Category == data.CategoryArmor {
		lightColor = "$252"
	}
	itemLogName := handler.BuildViewName(target, targetInfo)

	switch result.Result {
	case "success":
		target.EnchantLvl += int8(result.Amount)
		handler.SendItemStatusUpdate(sess, target, targetInfo)
		handler.SendItemNameUpdate(sess, target, targetInfo)
		sendEffectOnPlayer(sess, player.CharID, 2583) // 衝裝成功 GFX

		// S_ServerMessage 161: "%0%s 發出 %1 光芒變成 %2"
		resultDesc := "$247" // 更明亮 (+1)
		if result.Amount >= 2 {
			resultDesc = "$248" // 更加閃耀 (+2, +3)
		}
		handler.SendServerMessageArgs(sess, 161, itemLogName, lightColor, resultDesc)

		// 若已裝備則重算屬性
		if target.Equipped && s.deps.Equip != nil {
			s.deps.Equip.RecalcEquipStats(sess, player)
		}

		s.deps.Log.Info(fmt.Sprintf("衝裝成功  角色=%s  道具=%s  衝裝等級=%d", player.Name, targetInfo.Name, target.EnchantLvl))

	case "nochange":
		// S_ServerMessage 160: "%0%s 發出強烈 %1 光芒但 %2"
		handler.SendServerMessageArgs(sess, 160, itemLogName, lightColor, "$248")
		s.deps.Log.Info(fmt.Sprintf("衝裝無變化  角色=%s  道具=%s", player.Name, targetInfo.Name))

	case "break":
		// 裝備碎裂
		breakColor := lightColor
		if target.EnchantLvl < 0 {
			breakColor = "$246" // 詛咒物品用黑色
		}
		handler.SendServerMessageArgs(sess, 164, itemLogName, breakColor)

		destroyItem(s.deps, player, target, reasonEnchantBreak, "")

		s.deps.Log.Info(fmt.Sprintf("衝裝碎裂  角色=%s  道具=%s", player.Name, targetInfo.Name))

	case "minus":
		// 詛咒卷軸: -N
		target.EnchantLvl -= int8(result.Amount)
		handler.SendItemStatusUpdate(sess, target, targetInfo)
		handler.SendItemNameUpdate(sess, target, targetInfo)

		handler.SendServerMessageArgs(sess, 161, itemLogName, "$246", "$247")

		if target.Equipped && s.deps.Equip != nil {
			s.deps.Equip.RecalcEquipStats(sess, player)
		}

		s.deps.Log.Info(fmt.Sprintf("衝裝降級  角色=%s  道具=%s  衝裝等級=%d", player.Name, targetInfo.Name, target.EnchantLvl))
	}
}

// ---------- 試煉卷軸、毀滅盔甲的卷軸 ----------

const (
	trialWeaponScroll  int32 = 40660 // 試煉卷軸
	destroyArmorScroll int32 = 40075 // 毀滅盔甲的卷軸

	msgScrollScattered = 154 // \f1這個卷軸散開了。
	msgSkinItches      = 167 // \f1你的皮膚癢。
)

// isTrialWeapon 是試煉之劍 A～D。
func isTrialWeapon(itemID int32) bool { return itemID >= 246 && itemID <= 249 }

// armorCrumbles 是毀掉各種防具時的訊息，其他部位是「你的皮膚癢」。
var armorCrumbles = map[string]uint16{
	"cloak": 168, "armor": 169, "T": 170, "helm": 171, "glove": 172, "boots": 173, "shield": 174,
}

// destroyArmor 毀掉指定的一件防具；選到別的東西時只有卷軸會消失（l1j-tw C_ItemUSe 40075）。
func (s *ItemUseSystem) destroyArmor(sess *net.Session, player *world.PlayerInfo, scroll, target *world.InvItem, targetInfo *data.ItemInfo) {
	msg := uint16(msgScrollScattered)
	if targetInfo.Category == data.CategoryArmor {
		msg = cmp.Or(armorCrumbles[targetInfo.Type], msgSkinItches)
		destroyItem(s.deps, player, target, reasonDestroyScroll, "")
	}
	handler.SendServerMessage(sess, msg)
	s.consumeUsedItem(sess, player, scroll)
}

// ---------- 鑑定卷軸 ----------

// IdentifyItem 處理鑑定卷軸使用。
// C_USE_ITEM 接續資料: [D targetObjectID]
func (s *ItemUseSystem) IdentifyItem(sess *net.Session, r *packet.Reader, player *world.PlayerInfo, scroll *world.InvItem) {
	targetObjID := r.ReadD()

	target := player.Inv.FindByObjectID(targetObjID)
	if target == nil {
		return
	}

	targetInfo := s.deps.Items.Get(target.ItemID)
	if targetInfo == nil {
		return
	}

	// 設定鑑定旗標
	target.Identified = true

	// 發送完整狀態位元組更新（武器/防具屬性可見）
	handler.SendItemStatusUpdate(sess, target, targetInfo)

	// 發送祝福顏色更新
	handler.SendItemColor(sess, target.ObjectID, target.Bless)

	// 發送鑑定描述彈窗
	handler.SendIdentifyDesc(sess, target, targetInfo)

	// 消耗卷軸
	removed := player.Inv.RemoveItem(scroll.ObjectID, 1)
	if removed {
		handler.SendRemoveInventoryItem(sess, scroll.ObjectID)
	} else {
		handler.SendItemCountUpdate(sess, scroll)
	}
	handler.SendWeightUpdate(sess, player)
}

// ---------- 技能書 ----------

// spellBookPrefixes 技能書名稱前綴對照。
// Java 透過物品名稱 "魔法書(技能名)" → 技能名 來解析。
var spellBookPrefixes = []string{
	"魔法書(",    // Wizard / common
	"技術書(",    // Knight
	"精靈水晶(",   // Elf
	"黑暗精靈水晶(", // Dark Elf
	"龍騎士書板(",  // Dragon Knight
	"記憶水晶(",   // Illusionist
}

// extractSkillName 從技能書名稱中提取技能名。
func extractSkillName(itemName string) string {
	for _, prefix := range spellBookPrefixes {
		if len(itemName) > len(prefix) && itemName[:len(prefix)] == prefix {
			inner := itemName[len(prefix):]
			if len(inner) > 0 && inner[len(inner)-1] == ')' {
				return inner[:len(inner)-1]
			}
			return inner
		}
	}
	return ""
}

// UseSpellBook 處理技能書使用。
// 從物品名稱提取技能名，驗證職業/等級，學習技能。
func (s *ItemUseSystem) UseSpellBook(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem, itemInfo *data.ItemInfo) {
	skillName := extractSkillName(itemInfo.Name)
	if skillName == "" {
		s.deps.Log.Debug("spellbook: cannot extract skill name",
			zap.String("item_name", itemInfo.Name))
		return
	}

	skill := s.deps.Skills.GetByName(skillName)
	if skill == nil {
		s.deps.Log.Debug("spellbook: skill not found",
			zap.String("skill_name", skillName))
		return
	}

	// 檢查職業/等級需求
	reqLevel := s.deps.SpellbookReqs.GetLevelReq(player.ClassType, invItem.ItemID)
	if reqLevel == 0 {
		handler.SendServerMessage(sess, 264) // 你的職業無法使用此道具。
		return
	}
	if int(player.Level) < reqLevel {
		handler.SendServerMessageArgs(sess, 318, strconv.Itoa(reqLevel)) // 等級 %0以上才可使用此道具。
		return
	}

	// 檢查是否已學會
	for _, sid := range player.KnownSpells {
		if sid == skill.SkillID {
			handler.SendServerMessage(sess, 78) // 你已經學會了。
			return
		}
	}

	// 學習技能
	player.KnownSpells = append(player.KnownSpells, skill.SkillID)
	handler.SendAddSingleSkill(sess, skill)

	// 學習特效 (GFX 224)
	handler.SendSkillEffect(sess, player.CharID, 224)
	nearby := s.itemUseViewers(player, sess.ID)
	for _, other := range nearby {
		handler.SendSkillEffect(other.Session, player.CharID, 224)
	}

	// 消耗技能書
	removed := player.Inv.RemoveItem(invItem.ObjectID, 1)
	if removed {
		handler.SendRemoveInventoryItem(sess, invItem.ObjectID)
	} else {
		handler.SendItemCountUpdate(sess, invItem)
	}
	handler.SendWeightUpdate(sess, player)

	s.deps.Log.Info(fmt.Sprintf("玩家從技能書學習技能  角色=%s  技能=%s  技能ID=%d  書籍=%s", player.Name, skill.Name, skill.SkillID, itemInfo.Name))
}
