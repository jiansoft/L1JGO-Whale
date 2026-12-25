package handler

import (
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// --- 釣魚系統 ---
// Java: C_ItemUSe.startFishing、C_FishClick、FishingTimeController

const (
	magicFishingPole int32 = 41293 // 魔法釣竿
	fishingAction    byte  = 71    // ACTION_Fishing
)

// IsFishingPole 檢查物品是否為釣竿。
func IsFishingPole(itemID int32) bool { return itemID == magicFishingPole }

// IsFishingMap 檢查地圖是不是釣魚池。
func IsFishingMap(mapID int16) bool { return mapID == 5300 || mapID == 5301 }

// HandleFishingPole 處理使用釣竿；道具編號後面接著玩家點的水面座標（H x、H y）。
func HandleFishingPole(r *packet.Reader, player *world.PlayerInfo, deps *Deps) {
	x, y := int32(r.ReadH()), int32(r.ReadH())
	if deps.Fishing != nil {
		deps.Fishing.StartFishing(player, x, y)
	}
}

// HandleFishClick 處理 C_FishClick（opcode 62）— 取消釣魚。
func HandleFishClick(sess *net.Session, r *packet.Reader, deps *Deps) {
	player := deps.World.GetBySession(sess.ID)
	if player == nil || !player.Fishing {
		return
	}
	if deps.Fishing != nil {
		deps.Fishing.StopFishing(player)
	}
}

// --- 封包建構函式 ---

// SendFishingAction 發送釣魚動作封包。Exported for system package usage.
func SendFishingAction(sess *net.Session, player *world.PlayerInfo, fishX, fishY int32) {
	sess.Send(BuildFishingAction(player, fishX, fishY))
}

func BuildFishingAction(player *world.PlayerInfo, fishX, fishY int32) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_ACTION)
	w.WriteD(player.CharID)
	w.WriteC(fishingAction)
	w.WriteH(uint16(fishX))
	w.WriteH(uint16(fishY))
	return w.Bytes()
}
