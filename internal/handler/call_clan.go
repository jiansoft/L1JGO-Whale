package handler

import (
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// 呼喚盟友（Java: C_Attr.callClan）。
const (
	msgNothingHappened = 79  // 沒有任何事情發生。
	msgLandingBlocked  = 627 // 因你要去的地方有障礙物以致於無法直接傳送到該處。
	msgNoTeleportHere  = 647 // 這附近的能量影響到瞬間移動。在此地無法使用瞬間移動。
)

// handleCallClanYesNo 處理盟員答應盟主的呼喚：從可以傳送的地圖，傳送到盟主面前一格。
func handleCallClanYesNo(sess *net.Session, player *world.PlayerInfo, callerID int32, accepted bool, deps *Deps) {
	if !accepted || player.Paralyzed || player.Sleeped || deps.World == nil {
		return
	}
	caller := deps.World.GetByCharID(callerID)
	if caller == nil || caller.ClanID != player.ClanID {
		return
	}
	dx, dy := HeadingOffset(caller.Heading)
	x, y := caller.X+dx, caller.Y+dy
	stuck, blocked := false, deps.World.OccupantAt(x, y, caller.MapID) != 0
	if maps := deps.MapData; maps != nil {
		info := maps.GetInfo(player.MapID)
		stuck = info != nil && !info.Escapable && player.AccessLevel < 200
		blocked = blocked || !maps.IsPassablePoint(caller.MapID, x, y)
	}
	switch {
	case stuck:
		SendServerMessage(sess, msgNoTeleportHere)
		sendTeleportUnlock(sess)
	case !mayCallClan(caller, deps):
		SendServerMessage(sess, msgNothingHappened)
	case blocked:
		SendServerMessage(sess, msgLandingBlocked)
	default:
		TeleportPlayer(sess, player, x, y, caller.MapID, caller.Heading%4, deps)
	}
}

// mayCallClan 判斷 caller 站的地方能不能叫盟員過來：和結婚戒指一樣的三張地圖，城堡範圍裡只有攻城時可以。
func mayCallClan(caller *world.PlayerInfo, deps *Deps) bool {
	if ringTeleportAllowed(caller, deps) {
		return true
	}
	return caller.MapID == 4 && deps.Castle != nil && // 三張地圖裡只有大陸有城堡
		deps.Castle.IsWarNow(deps.Castles.GetCastleIDByArea(caller.X, caller.Y, caller.MapID))
}
