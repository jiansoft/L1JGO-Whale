package system

import (
	"strconv"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 地獄：PK 次數達到上限的玩家關在這裡，時間到才放回燃柳村（Java: L1PcInstance.beginHell、L1HellTimer）。
const hellBaseSeconds = 300

// sendToHell 依 PK 次數把玩家關進地獄。
func sendToHell(deps *handler.Deps, player *world.PlayerInfo) {
	player.HellTime = hellBaseSeconds * max(1, player.PKCount-9)
	player.Dirty = true
	handler.TeleportPlayer(player.Session, player, handler.HellX, handler.HellY, handler.HellMapID, 5, deps)
	handler.SendRedMessage(player.Session, 552, strconv.Itoa(int(player.PKCount)), strconv.Itoa(int(player.HellTime/60)))
}

// tickHell 每秒倒數；死亡期間不算時間。
func tickHell(deps *handler.Deps, player *world.PlayerInfo) {
	if player.HellTime <= 0 || player.Dead {
		return
	}
	player.HellTime--
	player.Dirty = true
	if player.HellTime == 0 {
		x, y, mapID := townReturn(deps, townOrcishForest)
		handler.TeleportPlayer(player.Session, player, x, y, mapID, 5, deps)
	}
}
