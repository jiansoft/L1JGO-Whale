package handler

import (
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 龍之血痕的狀態編號：第三階段龍的 NPC 編號。
const (
	BloodstainAntharas int32 = 97008
	BloodstainFafurion int32 = 97046
)

// canUseDragonKey 檢查所在位置能不能開龍門：城堡範圍與任務副本裡不行。
func canUseDragonKey(player *world.PlayerInfo, deps *Deps) bool {
	inCastle := deps.Castles != nil && deps.Castles.GetCastleIDByArea(player.X, player.Y, player.MapID) != 0
	return deps.DragonSlayer != nil && !inCastle && player.ShowID == 0
}

// HandleDragonKeyUse 使用龍之鑰匙，顯示龍門選單（Java: C_ItemUSe 47010）。
func HandleDragonKeyUse(sess *net.Session, player *world.PlayerInfo, invItem *world.InvItem, deps *Deps) {
	if !canUseDragonKey(player, deps) {
		SendServerMessage(sess, 79) // 沒有任何事情發生
		return
	}
	sendDragonGate(sess, invItem.ObjectID, deps.DragonSlayer.FreeGates())
}

// HandleDragonGateSelect 處理 C_Windows type=6：[D objectID][D gate]，在面前開啟選擇的龍門。
func HandleDragonGateSelect(sess *net.Session, player *world.PlayerInfo, r *packet.Reader, deps *Deps) {
	r.ReadD()
	gate := r.ReadD()
	if !canUseDragonKey(player, deps) {
		return
	}
	deps.DragonSlayer.OpenPortal(sess, player, gate)
}

// sendDragonGate 送出龍門選單，依序為安塔瑞斯、法利昂、林德拜爾、巴拉卡斯能不能選（Java: S_DragonGate）。
func sendDragonGate(sess *net.Session, objectID int32, gates [4]bool) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(102)
	w.WriteD(objectID)
	for _, open := range gates {
		if open {
			w.WriteC(1)
		} else {
			w.WriteC(0)
		}
	}
	sess.Send(w.Bytes())
}

// SendBloodstain 顯示龍之血痕圖示，0 分鐘取消；不是血痕的狀態回傳 false（Java: S_SkillIconBloodstain）。
func SendBloodstain(sess *net.Session, buffID int32, minutes int) bool {
	var icon byte
	switch buffID {
	case BloodstainAntharas:
		icon = 82
	case BloodstainFafurion:
		icon = 85
	default:
		return false
	}
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(100)
	w.WriteC(icon)
	w.WriteH(uint16(minutes))
	sess.Send(w.Bytes())
	return true
}
