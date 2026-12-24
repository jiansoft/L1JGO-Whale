package handler

import (
	"fmt"
	"strings"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// gmAccessLevel 是可使用 GM 指令的最低權限（docs/SETUP.md）。
const gmAccessLevel int16 = 200

// HandleGMCommand processes a "." prefixed GM command.
// Returns true if the text was a GM command (consumed), false otherwise.
// 權限不足時回傳 false，讓訊息照一般聊天處理。
func HandleGMCommand(sess *net.Session, player *world.PlayerInfo, text string, deps *Deps) bool {
	if player.AccessLevel < gmAccessLevel || !strings.HasPrefix(text, ".") {
		return false
	}

	// Parse command and arguments
	parts := strings.Fields(text[1:]) // strip leading "."
	if len(parts) == 0 {
		return true
	}

	cmd := strings.ToLower(parts[0])
	args := parts[1:]

	switch cmd {
	case "help":
		gmHelp(sess)
	case "level":
		gmLevel(sess, player, args, deps)
	case "hp":
		gmHP(sess, player, args, deps)
	case "mp":
		gmMP(sess, player, args, deps)
	case "heal":
		gmHeal(sess, player, deps)
	case "stat":
		gmStat(sess, player, args, deps)
	case "move", "warp", "teleport":
		gmMove(sess, player, args, deps)
	case "item":
		gmItem(sess, player, args, deps)
	case "gold", "adena":
		gmGold(sess, player, args, deps)
	case "lawful", "law", "l":
		gmLawful(sess, player, args, deps)
	case "spell":
		gmSpell(sess, player, args, deps)
	case "allskill":
		gmAllSkill(sess, player, deps)
	case "spawn":
		gmSpawn(sess, player, args, deps)
	case "kill":
		gmKill(sess, player, args, deps)
	case "killall":
		gmKillAll(sess, player, deps)
	case "speed":
		gmSpeed(sess, player, args, deps)
	case "who":
		gmWho(sess, deps)
	case "goto":
		gmGoto(sess, player, args, deps)
	case "recall":
		gmRecall(sess, player, args, deps)
	case "exp":
		gmExp(sess, player, args, deps)
	case "class":
		gmClass(sess, player, args, deps)
	case "save":
		gmSave(sess, player, deps)
	case "rez", "resurrect":
		gmRez(sess, player, args, deps)
	case "ac":
		gmShowInfo(sess, player)
	case "poly":
		gmPoly(sess, player, args, deps)
	case "polygfx":
		gmPolyGfx(sess, player, args, deps)
	case "undopoly":
		gmUndoPoly(sess, player, args, deps)
	case "loc", "pos", "coord":
		gmLoc(sess, player, args, deps)
	case "wall":
		gmWall(sess, player, args, deps)
	case "clearwall":
		gmClearWall(sess, player, deps)
	case "weather":
		gmWeather(sess, player, args, deps)
	case "buff":
		gmBuff(sess, player, args, deps)
	case "allbuff":
		gmAllBuff(sess, player, deps)
	case "clearbuff":
		gmClearBuff(sess, player, deps)
	case "poison":
		gmPoison(sess, player, args, deps)
	case "broken":
		gmBroken(sess, player, args, deps)
	case "water":
		gmWater(sess, player, args, deps)
	case "stresstest":
		gmStressTest(sess, player, args, deps)
	case "cleartest":
		gmClearTest(sess, player, deps)
	case "invisible":
		gmInvisible(sess, player, deps)
	case "slottest":
		gmSlotTest(sess, player, args)
	case "slotexpand":
		gmSlotExpand(sess, args)
	case "slotexpand2":
		gmSlotExpand2(sess, args)
	case "time":
		gmTime(sess, player, args, deps)
	case "chatng":
		gmChatBan(sess, player, args, deps)
	case "chat":
		gmWorldChat(sess, player, args, deps)
	case "cleaning":
		gmCleaning(player, deps)
	case "partyrecall":
		gmPartyRecall(sess, player, args, deps)
	case "present":
		gmPresent(sess, player, args, deps)
	case "lvpresent":
		gmLevelPresent(sess, player, args, deps)
	case "itemset":
		gmItemSet(sess, player, args, deps)
	case "summon":
		gmSummon(sess, player, args, deps)
	case "tospawn":
		gmToSpawn(sess, player, args, deps)
	case "findinvis":
		gmToggle(sess, args, cmd, "看見隱身的玩家", &player.FindInvis)
	case "hpbar":
		gmToggle(sess, args, cmd, "顯示血條", &player.HPBars)
	case "showtrap":
		gmToggle(sess, args, cmd, "顯示陷阱", &player.ShowTraps)
	case "announce":
		gmAnnounce(sess, player, strings.TrimSpace(strings.TrimSpace(text[1:])[len(parts[0]):]), deps)
	case "shutdown":
		gmShutdown(sess, player, args, deps)
	case "kick":
		gmKick(sess, player, args, deps)
	case "ban", "unban":
		gmBan(sess, player, args, cmd == "ban", deps)
	case "banip":
		gmBanIP(sess, player, args, deps)
	case "unbanip":
		gmUnbanIP(sess, player, args, deps)
	default:
		gmMsg(sess, "\\f3未知的GM指令: ."+cmd+"  輸入 .help 查看指令列表")
	}

	return true
}

// --- Helper ---

func gmMsg(sess *net.Session, msg string) {
	sendGlobalChat(sess, 9, msg) // type 9 = system message (green text)
}

func gmMsgf(sess *net.Session, format string, a ...any) {
	gmMsg(sess, fmt.Sprintf(format, a...))
}

// --- Commands ---

func gmHelp(sess *net.Session) {
	gmMsg(sess, "=== GM 指令列表 ===")
	gmMsg(sess, ".level <等級>  — 設定等級(1-99)")
	gmMsg(sess, ".hp <數值>  — 設定HP")
	gmMsg(sess, ".mp <數值>  — 設定MP")
	gmMsg(sess, ".heal  — 補滿HP/MP")
	gmMsg(sess, ".stat <str|dex|con|wis|int|cha> <數值>  — 設定屬性")
	gmMsg(sess, ".move <x> <y> [mapID]  — 傳送到座標")
	gmMsg(sess, ".item <itemID|中文名> [數量] 或 .item <物品> +強化 [數量]  — 給予物品")
	gmMsg(sess, ".gold <數量>  — 給予金幣")
	gmMsg(sess, ".lawful <+/-數值> [角色名稱]  — 調整正義值")
	gmMsg(sess, ".spell <skillID>  — 學習技能 (0=全部)")
	gmMsg(sess, ".allskill  — 學習該職業所有技能")
	gmMsg(sess, ".itemset [套裝名稱]  — 給予一整套道具(沒有參數時列出套裝)")
	gmMsg(sess, ".present <角色名|帳號|*> <物品> [+強化] [數量]  — 放進個人倉庫，不必在線上(*=所有帳號)")
	gmMsg(sess, ".lvpresent <最低等級> <最高等級> <物品> [+強化] [數量]  — 放進有該等級角色的帳號的個人倉庫")
	gmMsg(sess, ".spawn <npcID|名稱> [數量]  — 召喚NPC")
	gmMsg(sess, ".summon <npcID|名稱> [數量]  — 召喚怪物當隨從(一小時，不佔魅力)")
	gmMsg(sess, ".tospawn <npcID|名稱> / + / -  — 傳送到怪物的重生點，+ 下一個、- 上一個")
	gmMsg(sess, ".kill  — 殺死目標範圍內NPC")
	gmMsg(sess, ".killall  — 殺死附近所有NPC")
	gmMsg(sess, ".speed <0|1|2>  — 移動速度(0=正常,1=加速,2=勇水)")
	gmMsg(sess, ".who  — 列出線上玩家")
	gmMsg(sess, ".goto <玩家名>  — 傳送到玩家身邊")
	gmMsg(sess, ".recall <玩家名>  — 召喚玩家到身邊")
	gmMsg(sess, ".partyrecall <玩家名>  — 召喚玩家的整個隊伍到身邊")
	gmMsg(sess, ".findinvis on|off  — 看見隱身的玩家")
	gmMsg(sess, ".hpbar on|off  — 顯示附近怪物與玩家的血條")
	gmMsg(sess, ".showtrap on|off  — 顯示陷阱")
	gmMsg(sess, ".cleaning  — 清除所有地上的道具")
	gmMsg(sess, ".announce <內容>  — 全服公告")
	gmMsg(sess, ".shutdown <分鐘>  — 倒數關閉伺服器 (.shutdown cancel 取消)")
	gmMsg(sess, ".kick <玩家名>  — 讓玩家斷線")
	gmMsg(sess, ".chatng <玩家名> <分鐘>  — 禁言(0=解除)")
	gmMsg(sess, ".chat [on|off]  — 開關全體聊天(世界與交易頻道)")
	gmMsg(sess, ".ban <角色名|帳號>  — 封鎖帳號並斷線 (.unban 解除)")
	gmMsg(sess, ".banip [IP|角色名|帳號] [原因]  — 封鎖 IP (.unbanip 解除，沒有參數時列出名單)")
	gmMsg(sess, ".exp <數值>  — 給予經驗值")
	gmMsg(sess, ".class <0-6>  — 變更職業外觀")
	gmMsg(sess, ".rez [玩家名]  — 復活(自己或指定玩家)")
	gmMsg(sess, ".poly <polyID> [玩家名]  — 變身(自己或指定玩家)")
	gmMsg(sess, ".undopoly [玩家名]  — 解除變身")
	gmMsg(sess, ".save  — 手動存檔")
	gmMsg(sess, ".ac  — 顯示角色詳細資訊")
	gmMsg(sess, ".loc [玩家名]  — 顯示自己或指定玩家的當下座標")
	gmMsg(sess, ".wall [1|2|3]  — 測試牆壁: 1=隱形門 2=僅封包 3=可見門")
	gmMsg(sess, ".clearwall  — 清除測試牆壁")
	gmMsg(sess, ".buff <skillID>  — 強制套用buff(繞過驗證)")
	gmMsg(sess, ".allbuff  — 套用所有常用buff")
	gmMsg(sess, ".clearbuff  — 清除身上所有buff")
	gmMsg(sess, ".poison [damage|silence|para]  — 施加中毒(預設沉默毒/卡司特毒)")
	gmMsg(sess, ".broken [數值1-127]  — 將裝備武器耐久損壞值設為N(預設127極限損壞)")
	gmMsg(sess, ".water [on|off]  — 切換海底地圖的水顯示(預設依地圖設定)")
	gmMsg(sess, ".stresstest <npcID> [數量] [半徑]  — 壓力測試(預設10000隻,半徑50)")
	gmMsg(sess, ".cleartest  — 清除所有壓力測試怪物")
}
