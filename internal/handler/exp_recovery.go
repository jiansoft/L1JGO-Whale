package handler

import (
	"strconv"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// 找回死亡損失經驗（Java: C_NPCAction "exp" + C_Attr case 738、終極返生術 case 322）。
const (
	msgExpRecoverConfirm = 738 // 恢復經驗值需消耗%0金幣。想要恢復經驗值嗎?
	msgExpRecoverNone    = 739 // 現在不能恢復經驗值。
	msgNotEnoughAdena    = 189 // 金幣不足。
)

// handleExpRecoveryRequest 回應 NPC 的「恢復經驗值」選項。
func handleExpRecoveryRequest(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	if player.ExpRes != 1 {
		SendServerMessage(sess, msgExpRecoverNone)
		return
	}
	cost := deps.Scripting.CalcResExpCost(int(player.Level), int(player.Lawful))
	player.PendingYesNoType = msgExpRecoverConfirm
	SendYesNoDialog(sess, msgExpRecoverConfirm, strconv.Itoa(cost))
}

// handleExpRecoveryYesNo 玩家同意付費找回經驗。費用在此重新計算，不信任對話框當時的數字。
func handleExpRecoveryYesNo(sess *net.Session, player *world.PlayerInfo, accepted bool, deps *Deps) {
	if !accepted || player.ExpRes != 1 || deps.NpcSvc == nil {
		return
	}
	cost := deps.Scripting.CalcResExpCost(int(player.Level), int(player.Lawful))
	if !deps.NpcSvc.ConsumeAdena(sess, player, int32(cost)) {
		SendServerMessage(sess, msgNotEnoughAdena)
		return
	}
	restoreDeathExp(player, deps)
}

// restoreDeathExp 加回死亡損失的一部分經驗並清除可找回標記。
func restoreDeathExp(player *world.PlayerInfo, deps *Deps) {
	player.ExpRes = 0
	player.GresValid = false
	player.Dirty = true
	if exp := deps.Scripting.CalcResExp(int(player.Level)); exp > 0 && deps.Combat != nil {
		deps.Combat.AddExp(player, int32(exp))
	}
}
