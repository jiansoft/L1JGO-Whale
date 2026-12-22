package handler

import (
	"strconv"

	"github.com/l1jgo/server/internal/world"
)

// 地獄的進入點（Java: L1PcInstance.beginHell）。
const (
	HellX     int32 = 32701
	HellY     int32 = 32777
	HellMapID int16 = 666
)

// PolyRaceMapID 是寵物競速的賽場。
const PolyRaceMapID int16 = 5143

// SendHellTime 告訴服刑中的玩家還要在地獄待幾秒。
func SendHellTime(player *world.PlayerInfo) {
	if player.HellTime > 0 {
		SendRedMessage(player.Session, 637, strconv.Itoa(int(player.HellTime)))
	}
}
