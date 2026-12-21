package handler

import (
	"strconv"
	"strings"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// gmWall creates a collision wall (door) at the facing tile for testing.
// Usage: .wall [mode]
//
//	mode 1 (default): S_DoorPack(GfxId=0) + S_CHANGE_ATTR + S_REMOVE_OBJECT (invisible test)
//	mode 2: S_CHANGE_ATTR only (no door object)
//	mode 3: S_DoorPack(GfxId=0) + S_CHANGE_ATTR, keep visible (no remove)
func gmWall(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	mode := 1
	if len(args) > 0 {
		if m, err := strconv.Atoi(args[0]); err == nil && m >= 1 && m <= 6 {
			mode = m
		}
	}

	h := player.Heading
	if h < 0 || h > 7 {
		h = 0
	}
	tx := player.X + headingDX[h]
	ty := player.Y + headingDY[h]

	switch mode {
	case 1:
		// Door + S_CHANGE_ATTR + immediate S_REMOVE_OBJECT (try to keep passability but hide visual)
		door := &world.DoorInfo{
			ID: world.NextDoorID(), GfxID: 0, X: tx, Y: ty, MapID: player.MapID,
			MaxHP: 0, HP: 1, Direction: 0, LeftEdge: tx, RightEdge: tx, OpenStatus: world.DoorActionClose,
		}
		door2 := &world.DoorInfo{
			ID: world.NextDoorID(), GfxID: 0, X: tx, Y: ty, MapID: player.MapID,
			MaxHP: 0, HP: 1, Direction: 1, LeftEdge: ty, RightEdge: ty, OpenStatus: world.DoorActionClose,
		}
		deps.World.AddDoor(door)
		deps.World.AddDoor(door2)
		SendDoorPerceive(sess, door)
		SendDoorPerceive(sess, door2)
		// Immediately remove the visual objects — passability might persist
		SendRemoveObject(sess, door.ID)
		SendRemoveObject(sess, door2.ID)
		gmMsgf(sess, "模式1: 門+封包+移除視覺 (%d,%d)", tx, ty)

	case 2:
		// S_CHANGE_ATTR only (no door object)
		sendDoorAttr(sess, tx, ty, 0, false)
		sendDoorAttr(sess, tx, ty, 1, false)
		sendDoorAttr(sess, tx, ty+1, 0, false)
		sendDoorAttr(sess, tx-1, ty, 1, false)
		gmMsgf(sess, "模式2: 僅S_CHANGE_ATTR (%d,%d) 無門物件", tx, ty)

	case 3:
		// Door + S_CHANGE_ATTR, keep visible (no S_REMOVE_OBJECT) — same as old mode 1
		door := &world.DoorInfo{
			ID: world.NextDoorID(), GfxID: 0, X: tx, Y: ty, MapID: player.MapID,
			MaxHP: 0, HP: 1, Direction: 0, LeftEdge: tx, RightEdge: tx, OpenStatus: world.DoorActionClose,
		}
		door2 := &world.DoorInfo{
			ID: world.NextDoorID(), GfxID: 0, X: tx, Y: ty, MapID: player.MapID,
			MaxHP: 0, HP: 1, Direction: 1, LeftEdge: ty, RightEdge: ty, OpenStatus: world.DoorActionClose,
		}
		deps.World.AddDoor(door)
		deps.World.AddDoor(door2)
		SendDoorPerceive(sess, door)
		SendDoorPerceive(sess, door2)
		gmMsgf(sess, "模式3: 門+封包 保留視覺 (%d,%d) ID=%d,%d", tx, ty, door.ID, door2.ID)

	case 4:
		// Only S_DoorPack (no S_CHANGE_ATTR) + S_REMOVE_OBJECT — test if DoorPack alone blocks
		door := &world.DoorInfo{
			ID: world.NextDoorID(), GfxID: 0, X: tx, Y: ty, MapID: player.MapID,
			MaxHP: 0, HP: 1, Direction: 0, LeftEdge: tx, RightEdge: tx, OpenStatus: world.DoorActionClose,
		}
		deps.World.AddDoor(door)
		sendDoorPack(sess, door)
		SendRemoveObject(sess, door.ID)
		gmMsgf(sess, "模式4: 僅S_DoorPack+移除 無S_CHANGE_ATTR (%d,%d)", tx, ty)

	case 5:
		// S_CHANGE_ATTR comprehensive — block ALL surrounding edges
		// Block tile itself (both directions)
		sendDoorAttr(sess, tx, ty, 0, false)
		sendDoorAttr(sess, tx, ty, 1, false)
		// Block all 4 adjacent tiles' edges pointing toward (tx, ty)
		sendDoorAttr(sess, tx, ty+1, 0, false) // south tile "/" edge
		sendDoorAttr(sess, tx, ty+1, 1, false) // south tile "\" edge
		sendDoorAttr(sess, tx-1, ty, 0, false) // west tile "/" edge
		sendDoorAttr(sess, tx-1, ty, 1, false) // west tile "\" edge
		sendDoorAttr(sess, tx, ty-1, 0, false) // north tile "/" edge
		sendDoorAttr(sess, tx, ty-1, 1, false) // north tile "\" edge
		sendDoorAttr(sess, tx+1, ty, 0, false) // east tile "/" edge
		sendDoorAttr(sess, tx+1, ty, 1, false) // east tile "\" edge
		gmMsgf(sess, "模式5: 全方位S_CHANGE_ATTR (%d,%d) + 4鄰居", tx, ty)

	case 6:
		// Try S_DoorPack with dead status (37) + S_REMOVE_OBJECT — dead door might be invisible
		door := &world.DoorInfo{
			ID: world.NextDoorID(), GfxID: 0, X: tx, Y: ty, MapID: player.MapID,
			MaxHP: 0, HP: 1, Direction: 0, LeftEdge: tx, RightEdge: tx, OpenStatus: world.DoorActionClose,
		}
		door2 := &world.DoorInfo{
			ID: world.NextDoorID(), GfxID: 0, X: tx, Y: ty, MapID: player.MapID,
			MaxHP: 0, HP: 1, Direction: 1, LeftEdge: ty, RightEdge: ty, OpenStatus: world.DoorActionClose,
		}
		deps.World.AddDoor(door)
		deps.World.AddDoor(door2)
		// Send door pack + S_CHANGE_ATTR
		SendDoorPerceive(sess, door)
		SendDoorPerceive(sess, door2)
		// Then send "die" action to make them disappear visually
		sendDoorAction(sess, door.ID, world.DoorActionDie)
		sendDoorAction(sess, door2.ID, world.DoorActionDie)
		gmMsgf(sess, "模式6: 門+死亡動畫 (%d,%d) ID=%d,%d", tx, ty, door.ID, door2.ID)
	}
}

// gmClearWall removes all test walls/doors near the player.
func gmClearWall(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	removed := 0
	nearbyDoors := deps.World.GetNearbyDoors(player.X, player.Y, player.MapID)
	for _, d := range nearbyDoors {
		// Only remove GM-spawned doors (GfxId=0 or test doors at exact position)
		if d.GfxID == 0 || d.GfxID == 2618 {
			SendRemoveObject(sess, d.ID)
			// Make passable again
			sendDoorAttr(sess, d.EntranceX(), d.EntranceY(), d.Direction, true)
			deps.World.RemoveDoor(d.ID)
			removed++
		}
	}
	gmMsgf(sess, "已清除 %d 個測試牆壁", removed)
}

// gmTime 顯示或設定遊戲時間。
// 用法: .time          — 查看當前遊戲時間
//
//	.time set <小時>  — 強制設定遊戲時間（0-23）
func gmTime(sess *net.Session, _ *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) >= 2 && strings.ToLower(args[0]) == "set" {
		hour, err := strconv.Atoi(args[1])
		if err != nil || hour < 0 || hour > 23 {
			gmMsg(sess, "\\f3用法: .time set <0-23>")
			return
		}
		world.SetGameTimeOffset(hour)
		// 廣播新的 S_GameTime 給所有在線玩家
		gt := world.GameTimeNow()
		deps.World.AllPlayers(func(p *world.PlayerInfo) {
			sendGameTime(p.Session, gt.Seconds())
		})
		dayNight := "白天"
		if gt.IsNight() {
			dayNight = "夜晚"
		}
		gmMsgf(sess, "遊戲時間已設為 %02d:%02d (%s)", gt.Hour(), gt.Minute(), dayNight)
		return
	}

	gt := world.GameTimeNow()
	dayNight := "白天"
	if gt.IsNight() {
		dayNight = "夜晚"
	}
	gmMsgf(sess, "遊戲時間: %02d:%02d (%s)", gt.Hour(), gt.Minute(), dayNight)
}

func gmWeather(sess *net.Session, _ *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 1 {
		gmMsg(sess, ".weather <0-3, 17-19>  (0=clear, 1-3=snow, 17-19=rain)")
		return
	}
	val, err := strconv.Atoi(args[0])
	if err != nil {
		gmMsg(sess, ".weather <0-3, 17-19>")
		return
	}
	// Validate weather type (Java: 0=clear, 1-3=snow, 17-19=rain)
	valid := false
	for _, t := range []int{0, 1, 2, 3, 17, 18, 19} {
		if val == t {
			valid = true
			break
		}
	}
	if !valid {
		gmMsg(sess, "有效值: 0,1,2,3,17,18,19")
		return
	}
	deps.World.Weather = byte(val)
	deps.World.AllPlayers(func(p *world.PlayerInfo) {
		sendWeather(p.Session, byte(val))
	})
	gmMsgf(sess, "天氣已變更為 %d", val)
}
