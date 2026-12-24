package handler

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

func gmItem(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 1 {
		gmMsg(sess, "\\f3用法: .item <itemID|中文名> [數量] 或 .item <物品> +強化 [數量]")
		return
	}
	spec, ok := gmItemArg(sess, args, deps)
	if !ok {
		return
	}
	if player.Inv.IsFull() {
		gmMsg(sess, "\\f3背包已滿")
		return
	}
	deps.GMCmd.GiveItem(sess, player, spec.info.ItemID, spec.count, spec.enchant)
	gmMsgf(sess, "已給予 %s x%d", spec.name(), spec.count)
}

// gmItemSpec 是指令指定的道具、數量與強化值。
type gmItemSpec struct {
	info    *data.ItemInfo
	count   int32
	enchant int8
}

func (g gmItemSpec) stackable() bool {
	return g.info.Stackable || g.info.ItemID == world.AdenaItemID
}

func (g gmItemSpec) name() string {
	if g.enchant > 0 {
		return fmt.Sprintf("+%d %s", g.enchant, g.info.Name)
	}
	return g.info.Name
}

// gmItemArg 解析「<道具> [+強化] [數量]」；參數不正確時告訴 GM 原因並回傳 false。
func gmItemArg(sess *net.Session, args []string, deps *Deps) (spec gmItemSpec, ok bool) {
	itemArg, count, enchant, enchantSpecified, parseErr := parseGMItemArgs(args)
	if parseErr != "" {
		gmMsg(sess, "\\f3"+parseErr)
		return spec, false
	}

	itemInfo := resolveItemArg(deps, itemArg)
	if itemInfo == nil {
		// 中文查詢若有多筆候選，列出前 10 筆
		if _, err := strconv.Atoi(itemArg); err != nil {
			candidates := deps.Items.FindByName(itemArg)
			if len(candidates) > 1 {
				gmMsgf(sess, "\\f3找到 %d 筆，請更精確：", len(candidates))
				limit := len(candidates)
				if limit > 10 {
					limit = 10
				}
				for i := 0; i < limit; i++ {
					gmMsgf(sess, "  %s (id=%d)", candidates[i].Name, candidates[i].ItemID)
				}
				return spec, false
			}
		}
		gmMsgf(sess, "\\f3找不到物品: %s", itemArg)
		return spec, false
	}

	canEnchant := itemInfo.Category == data.CategoryWeapon || itemInfo.Category == data.CategoryArmor
	if enchantSpecified && !canEnchant {
		gmMsg(sess, "\\f3只有武器或防具可以指定強化值")
		return spec, false
	}
	if !canEnchant {
		enchant = 0
	}
	spec = gmItemSpec{info: itemInfo, count: count, enchant: enchant}
	if !spec.stackable() && count > 10 {
		gmMsg(sess, "\\f3不可以堆疊的物品一次創造數量禁止超過10")
		return spec, false
	}
	return spec, true
}

// gmItemSet 給自己一整套道具（Java: L1CreateItemSet）；沒有參數時列出套裝名稱。
func gmItemSet(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) == 0 {
		gmMsg(sess, "用法: .itemset <套裝名稱>  可用的套裝："+strings.Join(deps.ItemSets.Names(), "、"))
		return
	}
	name := strings.Join(args, " ")
	items := deps.ItemSets.Get(name)
	if items == nil {
		gmMsgf(sess, "\\f3%s 是未定義的套裝。", name)
		return
	}
	for _, it := range items {
		if player.Inv.IsFull() {
			gmMsg(sess, "\\f3背包已滿，沒有全部給完")
			return
		}
		deps.GMCmd.GiveItem(sess, player, it.ItemID, it.Count, it.Enchant)
	}
	gmMsgf(sess, "已給予套裝 %s", name)
}

func parseGMItemArgs(args []string) (itemArg string, count int32, enchant int8, enchantSpecified bool, errMsg string) {
	count = 1
	itemEnd := len(args)

	switch {
	case len(args) >= 3 && isGMItemSignedInt(args[len(args)-2]) && isGMItemPositiveInt(args[len(args)-1]):
		e, ok := parseGMItemEnchant(args[len(args)-2])
		if !ok {
			return "", 0, 0, false, "無效的強化值"
		}
		c, _ := strconv.Atoi(args[len(args)-1])
		enchant = e
		count = int32(c)
		enchantSpecified = true
		itemEnd = len(args) - 2

	case len(args) >= 3 && isGMItemPositiveInt(args[len(args)-2]) && isGMItemSignedInt(args[len(args)-1]):
		c, _ := strconv.Atoi(args[len(args)-2])
		e, ok := parseGMItemEnchant(args[len(args)-1])
		if !ok {
			return "", 0, 0, false, "無效的強化值"
		}
		count = int32(c)
		enchant = e
		enchantSpecified = true
		itemEnd = len(args) - 2

	case len(args) >= 3 && isGMItemPositiveInt(args[len(args)-2]) && isGMItemPlainInt(args[len(args)-1]):
		c, _ := strconv.Atoi(args[len(args)-2])
		e, ok := parseGMItemEnchant(args[len(args)-1])
		if !ok {
			return "", 0, 0, false, "無效的強化值"
		}
		count = int32(c)
		enchant = e
		enchantSpecified = true
		itemEnd = len(args) - 2

	case len(args) >= 2 && isGMItemSignedInt(args[len(args)-1]):
		e, ok := parseGMItemEnchant(args[len(args)-1])
		if !ok {
			return "", 0, 0, false, "無效的強化值"
		}
		enchant = e
		enchantSpecified = true
		itemEnd = len(args) - 1

	case len(args) >= 2 && isGMItemPositiveInt(args[len(args)-1]):
		c, _ := strconv.Atoi(args[len(args)-1])
		count = int32(c)
		itemEnd = len(args) - 1
	}

	if itemEnd <= 0 {
		return "", 0, 0, false, "缺少物品名稱或 ID"
	}
	if count <= 0 {
		return "", 0, 0, false, "無效的物品數量"
	}
	return strings.Join(args[:itemEnd], " "), count, enchant, enchantSpecified, ""
}

func parseGMItemEnchant(s string) (int8, bool) {
	v, err := strconv.Atoi(s)
	if err != nil || v < -127 || v > 127 {
		return 0, false
	}
	return int8(v), true
}

func isGMItemSignedInt(s string) bool {
	if len(s) < 2 || (s[0] != '+' && s[0] != '-') {
		return false
	}
	_, err := strconv.Atoi(s)
	return err == nil
}

func isGMItemPositiveInt(s string) bool {
	if !isGMItemPlainInt(s) {
		return false
	}
	v, _ := strconv.Atoi(s)
	return v > 0 && v <= math.MaxInt32
}

func isGMItemPlainInt(s string) bool {
	if s == "" || s[0] == '+' || s[0] == '-' {
		return false
	}
	_, err := strconv.Atoi(s)
	return err == nil
}

// resolveItemArg 將 .item 第一個參數解析為 ItemInfo。
// 數字 → 直接 Get(id)；非數字 → FindByName 完全相符優先，僅單筆時回傳。
func resolveItemArg(deps *Deps, arg string) *data.ItemInfo {
	if id, err := strconv.Atoi(arg); err == nil {
		return deps.Items.Get(int32(id))
	}
	results := deps.Items.FindByName(arg)
	if len(results) == 1 {
		return results[0]
	}
	return nil
}

func gmGold(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 1 {
		gmMsg(sess, "\\f3用法: .gold <數量>")
		return
	}
	amount, err := strconv.Atoi(args[0])
	if err != nil || amount <= 0 {
		gmMsg(sess, "\\f3無效的金幣數量")
		return
	}

	deps.GMCmd.GiveGold(sess, player, int32(amount))

	gmMsgf(sess, "已給予 %d 金幣 (持有: %d)", amount, player.Inv.GetAdena())
}
