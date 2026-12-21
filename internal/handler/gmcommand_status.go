package handler

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// gmBuff 強制套用指定 buff（繞過已學/MP/材料驗證）。
// 用法: .buff <skillID>
func gmBuff(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 1 {
		gmMsg(sess, "\\f3用法: .buff <skillID>")
		return
	}
	skillID, err := strconv.Atoi(args[0])
	if err != nil {
		gmMsg(sess, "\\f3技能ID必須是數字")
		return
	}
	if deps.Skill == nil {
		gmMsg(sess, "\\f3技能系統未初始化")
		return
	}
	ok := deps.Skill.ApplyGMBuff(player, int32(skillID))
	if !ok {
		gmMsgf(sess, "\\f3未知的技能ID: %d", skillID)
		return
	}
	skill := deps.Skills.Get(int32(skillID))
	name := fmt.Sprintf("%d", skillID)
	if skill != nil {
		name = skill.Name
	}
	gmMsgf(sess, "\\f=已套用 buff: %s (ID:%d)", name, skillID)
}

// gmAllBuff 套用所有常用 buff。
// 用法: .allbuff
func gmAllBuff(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	if deps.Skill == nil {
		gmMsg(sess, "\\f3技能系統未初始化")
		return
	}
	// 常用 buff 列表
	buffList := []int32{
		3,  // 保護罩 Shield (AC-2)
		8,  // 神聖武器 Holy Weapon (dmg+1, hit+1)
		42, // 體魄強健術 Physical Enchant STR (STR+5)
		43, // 加速術 Haste (移動加速)
		32, // 冥想術 Meditation (MPR+5)
		14, // 負重強化 Decrease Weight (負重+180)
	}
	count := 0
	for _, sid := range buffList {
		if deps.Skill.ApplyGMBuff(player, sid) {
			count++
		}
	}
	gmMsgf(sess, "\\f=已套用 %d 個常用 buff", count)
}

// gmClearBuff 清除身上所有 buff（含不可取消的覺醒類）。
// 用法: .clearbuff
func gmClearBuff(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	if deps.Skill == nil {
		gmMsg(sess, "\\f3技能系統未初始化")
		return
	}
	before := 0
	if player.ActiveBuffs != nil {
		before = len(player.ActiveBuffs)
	}
	deps.Skill.GMClearAllStatuses(player)
	gmMsgf(sess, "\\f=已清除 %d 個 buff（含中毒/詛咒/麻痺/隱身）", before)
}

// gmPoison 對自己施加中毒（預設沉默毒/卡司特毒）。
// 用法: .poison              → 沉默毒（卡司特毒）
//
//	.poison damage           → 傷害毒
//	.poison silence          → 沉默毒（同預設）
//	.poison para             → 麻痺毒延遲
func gmPoison(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if deps.GMCmd == nil {
		gmMsg(sess, "\\f3GM 指令系統未初始化")
		return
	}
	// 注意：ptype 對應 npc.PoisonAtk（不是內部 PoisonType）。
	// 1=傷害毒、2=沉默毒、4=麻痺毒延遲，與怪物施毒走完全相同的程式路徑。
	ptype := byte(2) // 預設沉默毒（卡司特毒）
	label := "沉默毒（卡司特毒）"
	if len(args) >= 1 {
		switch strings.ToLower(args[0]) {
		case "damage", "dmg", "1":
			ptype = 1
			label = "傷害毒"
		case "silence", "mute", "2":
			ptype = 2
			label = "沉默毒（卡司特毒）"
		case "para", "paralysis", "4":
			ptype = 4
			label = "麻痺毒"
		default:
			gmMsg(sess, "\\f3用法: .poison [damage|silence|para]")
			return
		}
	}
	if !deps.GMCmd.ApplyPoison(player, ptype) {
		gmMsg(sess, "\\f3已中毒，請先解毒（.clearbuff）")
		return
	}
	gmMsgf(sess, "\\f=已施加 %s", label)
}

// gmWater 切換目前玩家是否在海底地圖看到水（不影響地圖實際 underwater 屬性與其他玩家）。
// 用法: .water           → 切換 on/off
//
//	.water on        → 強制顯示水（依地圖設定）
//	.water off       → 海底地圖也不顯示水
//
// 切換後立即重送 S_MapID 讓客戶端套用新狀態。
func gmWater(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) >= 1 {
		switch strings.ToLower(args[0]) {
		case "on", "1", "true":
			player.WaterOff = false
		case "off", "0", "false":
			player.WaterOff = true
		default:
			gmMsg(sess, "\\f3用法: .water [on|off]")
			return
		}
	} else {
		player.WaterOff = !player.WaterOff
	}
	sendMapIDForPlayer(sess, player, player.MapID, deps)
	if player.WaterOff {
		gmMsg(sess, "\\f=已關閉水的顯示（海底地圖不再顯示水）")
	} else {
		gmMsg(sess, "\\f=已開啟水的顯示（依地圖設定）")
	}
}

// gmBroken 將自己當前裝備的武器耐久損壞值設為指定值（預設 127 極限損壞）。
// 用法: .broken              → Durability = 127
//
//	.broken 30               → Durability = 30
func gmBroken(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if deps.GMCmd == nil {
		gmMsg(sess, "\\f3GM 指令系統未初始化")
		return
	}
	amount := int8(127)
	if len(args) >= 1 {
		v, err := strconv.Atoi(args[0])
		if err != nil || v < 1 || v > 127 {
			gmMsg(sess, "\\f3用法: .broken [數值1-127]")
			return
		}
		amount = int8(v)
	}
	name, ok := deps.GMCmd.BreakWeapon(player, amount)
	if !ok {
		gmMsg(sess, "\\f3未裝備武器")
		return
	}
	gmMsgf(sess, "\\f=已將 %s 損壞值設為 %d", name, amount)
}
