package handler

import (
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// HandleCallPlayer 處理 C_OPCODE_SUMMON（185）：GM 在客戶端用「傳送到玩家身邊」的功能，
// 封包內容是玩家名稱。Java: C_CallPlayer — 只有 GM 能用，傳到目標周圍 1～2 格的隨機位置。
func HandleCallPlayer(sess *net.Session, r *packet.Reader, deps *Deps) {
	name := r.ReadS()
	player := deps.World.GetBySession(sess.ID)
	if player == nil || player.AccessLevel < gmAccessLevel || name == "" {
		return
	}
	target := deps.World.GetByName(name)
	if target == nil {
		return
	}
	x, y := randomSpotNear(target, deps)
	teleportPlayer(sess, player, x, y, target.MapID, player.Heading, deps)
}

// randomSpotNear 在玩家周圍 1～2 格找一個可站的位置（Java L1Location.randomLocation(loc, 1, 2, false)），
// 找不到就用玩家自己的位置。
func randomSpotNear(target *world.PlayerInfo, deps *Deps) (int32, int32) {
	for range 20 {
		dx, dy := int32(world.RandInt(5))-2, int32(world.RandInt(5))-2
		if dx == 0 && dy == 0 {
			continue
		}
		x, y := target.X+dx, target.Y+dy
		if deps.MapData == nil || deps.MapData.IsPassablePoint(target.MapID, x, y) {
			return x, y
		}
	}
	return target.X, target.Y
}
