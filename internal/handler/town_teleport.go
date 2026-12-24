package handler

import (
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// townMapID 是三個有便利傳送的村莊所在的地圖。
const townMapID int16 = 4

// area 是地圖上的矩形範圍，含邊界。
type area struct{ x1, y1, x2, y2 int32 }

func (a area) contains(x, y int32) bool {
	return x >= a.x1 && x <= a.x2 && y >= a.y1 && y <= a.y2
}

func (a area) random() (x, y int32) {
	return a.x1 + int32(world.RandInt(int(a.x2-a.x1)+1)), a.y1 + int32(world.RandInt(int(a.y2-a.y1)+1))
}

// townTeleport 是一個村莊的便利傳送：人要在 bounds 內的安全區才能用，落點在 points 指定的範圍裡隨機。
type townTeleport struct {
	bounds area
	points []area
}

// townTeleports 的索引是客戶端的村莊編號；落點與 l1j-tw C_SendLocation 相同。
var townTeleports = map[uint16]townTeleport{
	1: { // 亞丁：北邊、中心、教堂
		bounds: area{33862, 33080, 34219, 33429},
		points: []area{{34079, 33136, 34090, 33150}, {33970, 33243, 33979, 33256}, {33925, 33351, 33938, 33359}},
	},
	2: { // 古魯丁：北邊、南邊
		bounds: area{32584, 32708, 32649, 32832},
		points: []area{{32615, 32719, 32625, 32725}, {32621, 32788, 32629, 32800}},
	},
	3: { // 奇岩：北邊、南邊
		bounds: area{33333, 32633, 33547, 32895},
		points: []area{{33501, 32765, 33511, 32773}, {33440, 32784, 33450, 32794}},
	},
}

// handleTownTeleport 處理村莊內的便利傳送：[H 村莊][H 地點]。
//
// l1j-tw 沒有檢查玩家在哪裡，任何地方都能傳到同座標的位置；這裡限定人在該村的安全區內。
func handleTownTeleport(sess *net.Session, player *world.PlayerInfo, r *packet.Reader, deps *Deps) {
	town, point := townTeleports[r.ReadH()], int(r.ReadH())
	if point >= len(town.points) || !canTownTeleport(player, town.bounds, deps) {
		sendTeleportUnlock(sess)
		return
	}
	for range 20 { // 範圍裡有少數格子不能站
		x, y := town.points[point].random()
		if !deps.MapData.IsPassablePoint(townMapID, x, y) {
			continue
		}
		cancelTradeIfActive(player, deps)
		teleportPlayer(sess, player, x, y, townMapID, player.Heading, deps)
		sendTownTeleport(sess, x, y)
		return
	}
	sendTeleportUnlock(sess)
}

func canTownTeleport(player *world.PlayerInfo, town area, deps *Deps) bool {
	if player.Dead || player.Paralyzed || player.Sleeped || player.PrivateShop || deps.MapData == nil {
		return false
	}
	return player.MapID == townMapID && town.contains(player.X, player.Y) &&
		deps.MapData.IsSafetyZone(townMapID, player.X, player.Y)
}

// sendTownTeleport 發送 S_PacketBox(176)：便利傳送完成。
func sendTownTeleport(sess *net.Session, x, y int32) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(176)
	w.WriteC(1)
	w.WriteH(uint16(x))
	w.WriteH(uint16(y))
	sess.Send(w.Bytes())
}

// handleShareLocation 把座標傳給另一位玩家：[S 名字][H 地圖][H x][H y][C 訊息編號]。
func handleShareLocation(sess *net.Session, player *world.PlayerInfo, r *packet.Reader, deps *Deps) {
	name := r.ReadS()
	mapID, x, y, msgID := r.ReadH(), r.ReadH(), r.ReadH(), r.ReadC()
	if name == "" {
		return
	}
	// 座標由客戶端提供，不存在的地點不轉送給別人的客戶端
	if deps.MapData != nil && !deps.MapData.IsInMap(int16(mapID), int32(x), int32(y)) {
		return
	}
	target := deps.World.GetByName(name)
	if target == nil {
		sendServerMessageArgs(sess, 73, name) // 不在線上
		return
	}
	if IsExcluded(target, player.Name) {
		sendServerMessageArgs(sess, 117, name) // 對方拒絕接收
		return
	}
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(0x6f) // S_PacketBox 子類型：座標
	w.WriteS(player.Name)
	w.WriteH(mapID)
	w.WriteH(x)
	w.WriteH(y)
	w.WriteC(msgID)
	target.Session.Send(w.Bytes())
	sendServerMessageArgs(sess, 1783, name) // 已傳送座標給對方
}
