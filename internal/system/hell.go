package system

import (
	"strconv"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 地獄：PK 次數達到上限的玩家關在這裡，時間到才放回燃柳村（Java: L1PcInstance.beginHell、L1HellTimer）。
const hellBaseSeconds = 300

// sentenceToHell 依 PK 次數判刑，由 tickHell 在一秒內送進地獄。
// 不立刻傳送，因為範圍魔法可能還在處理其他目標。
func sentenceToHell(player *world.PlayerInfo) {
	player.HellTime = hellBaseSeconds * max(1, player.PKCount-9)
	player.HellBound = true
	player.Dirty = true
}

// tickHell 每秒倒數；死亡期間不算時間。
func tickHell(deps *handler.Deps, player *world.PlayerInfo) {
	if player.HellTime <= 0 || player.Dead {
		return
	}
	if player.HellBound {
		player.HellBound = false
		handler.TeleportPlayer(player.Session, player, handler.HellX, handler.HellY, handler.HellMapID, 5, deps)
		handler.SendRedMessage(player.Session, 552, strconv.Itoa(int(player.PKCount)), strconv.Itoa(int(player.HellTime/60)))
		return
	}
	player.HellTime--
	player.Dirty = true
	if player.HellTime == 0 {
		x, y, mapID := townReturn(deps, townOrcishForest)
		handler.TeleportPlayer(player.Session, player, x, y, mapID, 5, deps)
	}
}
