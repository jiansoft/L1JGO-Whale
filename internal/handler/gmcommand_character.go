package handler

import (
	"strconv"
	"strings"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

func gmLevel(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 1 {
		gmMsg(sess, "\\f3用法: .level <等級>")
		return
	}
	lv, err := strconv.Atoi(args[0])
	if err != nil || lv < 1 || lv > 99 {
		gmMsg(sess, "\\f3等級必須在 1-99 之間")
		return
	}

	deps.GMCmd.SetLevel(sess, player, lv)

	gmMsgf(sess, "等級已設為 %d (HP:%d MP:%d)", lv, player.MaxHP, player.MaxMP)
}

func gmHP(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 1 {
		gmMsg(sess, "\\f3用法: .hp <數值>")
		return
	}
	val, err := strconv.Atoi(args[0])
	if err != nil || val < 0 {
		gmMsg(sess, "\\f3無效的HP數值")
		return
	}

	deps.GMCmd.SetHP(sess, player, val)
	gmMsgf(sess, "HP 已設為 %d/%d", player.HP, player.MaxHP)
}

func gmMP(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 1 {
		gmMsg(sess, "\\f3用法: .mp <數值>")
		return
	}
	val, err := strconv.Atoi(args[0])
	if err != nil || val < 0 {
		gmMsg(sess, "\\f3無效的MP數值")
		return
	}

	deps.GMCmd.SetMP(sess, player, val)
	gmMsgf(sess, "MP 已設為 %d/%d", player.MP, player.MaxMP)
}

func gmHeal(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	deps.GMCmd.FullHeal(sess, player)
	gmMsg(sess, "HP/MP 已補滿")
}

func gmStat(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 2 {
		gmMsg(sess, "\\f3用法: .stat <str|dex|con|wis|int|cha> <數值>")
		return
	}
	val, err := strconv.Atoi(args[1])
	if err != nil || val < 1 || val > 127 {
		gmMsg(sess, "\\f3屬性數值必須在 1-127 之間")
		return
	}

	stat := strings.ToLower(args[0])
	v := int16(val)
	switch stat {
	case "str", "dex", "con", "wis", "int", "cha":
		deps.GMCmd.SetStat(sess, player, stat, v)
	default:
		gmMsg(sess, "\\f3未知的屬性: "+stat)
		return
	}

	gmMsgf(sess, "%s 已設為 %d", strings.ToUpper(stat), val)
}

func gmMove(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 2 {
		gmMsg(sess, "\\f3用法: .move <x> <y> [mapID]")
		return
	}
	x, err := strconv.Atoi(args[0])
	if err != nil {
		gmMsg(sess, "\\f3無效的X座標")
		return
	}
	y, err := strconv.Atoi(args[1])
	if err != nil {
		gmMsg(sess, "\\f3無效的Y座標")
		return
	}
	mapID := int(player.MapID)
	if len(args) >= 3 {
		mapID, err = strconv.Atoi(args[2])
		if err != nil {
			gmMsg(sess, "\\f3無效的地圖ID")
			return
		}
	}

	teleportPlayer(sess, player, int32(x), int32(y), int16(mapID), 5, deps)
	gmMsgf(sess, "已傳送至 (%d, %d) 地圖 %d", x, y, mapID)
}

func gmLawful(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if deps == nil || deps.GMCmd == nil {
		gmMsg(sess, "\\f3GM 指令系統未初始化")
		return
	}
	if len(args) < 1 || len(args) > 2 {
		gmMsg(sess, "\\f3用法: .lawful <+/-數值> [角色名稱]")
		return
	}
	arg := args[0]
	if len(arg) < 2 || (arg[0] != '+' && arg[0] != '-') {
		gmMsg(sess, "\\f3用法: .lawful <+/-數值> [角色名稱]")
		return
	}
	delta64, err := strconv.ParseInt(arg, 10, 32)
	if err != nil {
		gmMsg(sess, "\\f3正義值調整量必須是 -2147483648 到 2147483647 之間的整數")
		return
	}

	target := player
	if len(args) == 2 && !strings.EqualFold(args[1], "me") {
		if deps.World == nil {
			gmMsg(sess, "\\f3世界狀態尚未初始化，無法指定角色")
			return
		}
		target = deps.World.GetByName(args[1])
		if target == nil {
			gmMsgf(sess, "\\f3找不到線上角色: %s", args[1])
			return
		}
	}

	targetSess := sess
	if target.Session != nil {
		targetSess = target.Session
	}
	deps.GMCmd.AdjustLawful(targetSess, target, int32(delta64))
	gmMsgf(sess, "%s 正義值已調整 %+d，目前 %d", target.Name, int32(delta64), target.Lawful)
}

func gmSpeed(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 1 {
		gmMsg(sess, "\\f3用法: .speed <0-4>  (0=正常,1=加速,2=勇水,3=巧克力蛋糕,4=精靈餅乾)")
		return
	}
	spd, err := strconv.Atoi(args[0])
	if err != nil || spd < 0 || spd > 4 {
		gmMsg(sess, "\\f3速度必須在 0-4 之間")
		return
	}

	// 先清除舊狀態
	player.MoveSpeed = 0
	player.BraveSpeed = 0
	player.HasteTicks = 0
	player.BraveTicks = 0

	const dur = 3600       // 封包中的秒數
	const ticks = 3600 * 5 // 內部 tick 數（1小時）

	switch spd {
	case 0:
		// 取消全部：分別發送 haste 和 brave 取消封包
		sendSpeedPacket(sess, player.CharID, 0, 0)
		sendBravePacket(sess, player.CharID, 0, 0)
	case 1:
		// 一段加速（移動加速）
		player.MoveSpeed = 1
		player.HasteTicks = ticks
		sendSpeedPacket(sess, player.CharID, 1, dur)
	case 2:
		// 二段加速（移動 + 勇敢藥水）
		player.MoveSpeed = 1
		player.BraveSpeed = 1
		player.HasteTicks = ticks
		player.BraveTicks = ticks
		sendSpeedPacket(sess, player.CharID, 1, dur)
		sendBravePacket(sess, player.CharID, 1, dur)
	case 3:
		// 巧克力蛋糕（移動 + 超級勇敢 braveSpeed=5）
		player.MoveSpeed = 1
		player.BraveSpeed = 5
		player.HasteTicks = ticks
		player.BraveTicks = ticks
		sendSpeedPacket(sess, player.CharID, 1, dur)
		sendBravePacket(sess, player.CharID, 5, dur)
	case 4:
		// 精靈餅乾（移動 + 精靈勇敢 braveSpeed=3）
		player.MoveSpeed = 1
		player.BraveSpeed = 3
		player.HasteTicks = ticks
		player.BraveTicks = ticks
		sendSpeedPacket(sess, player.CharID, 1, dur)
		sendBravePacket(sess, player.CharID, 3, dur)
	}

	// 廣播給附近玩家
	nearby := deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, sess.ID, player.ShowID)
	for _, other := range nearby {
		sendSpeedPacket(other.Session, player.CharID, player.MoveSpeed, 0)
		if player.BraveSpeed > 0 {
			sendBravePacket(other.Session, player.CharID, player.BraveSpeed, 0)
		} else if spd == 0 {
			sendBravePacket(other.Session, player.CharID, 0, 0)
		}
	}

	// 更新角色狀態（讓客戶端 buff 圖標正確顯示）
	SendPlayerStatus(sess, player)

	names := []string{"正常", "加速", "勇敢藥水", "巧克力蛋糕", "精靈餅乾"}
	gmMsgf(sess, "移動速度已設為: %s", names[spd])
}

// gmInvisible 切換 GM 隱身狀態（不受 Cancellation 影響的純旗標隱身）。
func gmInvisible(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	player.Invisible = !player.Invisible
	SendInvisible(sess, player.CharID, player.Invisible)

	ws := deps.World
	nearby := ws.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, sess.ID, player.ShowID)

	if player.Invisible {
		// 隱身：周圍玩家移除我的角色顯示
		for _, other := range nearby {
			SendRemoveObject(other.Session, player.CharID)
		}
		gmMsg(sess, "\\f2GM 隱身已開啟。")
	} else {
		// 解除隱身：周圍玩家重新顯示我
		for _, other := range nearby {
			SendPutObject(other.Session, player)
		}
		gmMsg(sess, "\\f2GM 隱身已關閉。")
	}
}
