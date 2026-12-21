package handler

import (
	"strconv"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

func gmPoly(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 1 {
		gmMsg(sess, "\\f3用法: .poly <polyID> [玩家名]")
		return
	}
	polyID, err := strconv.Atoi(args[0])
	if err != nil || polyID <= 0 {
		gmMsg(sess, "\\f3無效的變身ID")
		return
	}

	target := player
	if len(args) >= 2 {
		target = deps.World.GetByName(args[1])
		if target == nil {
			gmMsgf(sess, "\\f3找不到玩家: %s", args[1])
			return
		}
	}

	if deps.Polys == nil {
		gmMsg(sess, "\\f3變身資料未載入")
		return
	}

	poly := deps.Polys.GetByID(int32(polyID))
	if poly == nil {
		gmMsgf(sess, "\\f3找不到變身形態: %d", polyID)
		return
	}

	if deps.Polymorph != nil {
		deps.Polymorph.DoPoly(target, int32(polyID), 7200, data.PolyCauseGM)
	}
	gmMsgf(sess, "已將 %s 變身為 %s (GFX:%d)", target.Name, poly.Name, polyID)
}

// gmPolyGfx directly changes the player's sprite to any GFX ID, bypassing
// the polymorph data table. Usage: .polygfx <gfxID> [玩家名]
// Revert with .undopoly.
func gmPolyGfx(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 1 {
		gmMsg(sess, "\\f3用法: .polygfx <gfxID> [玩家名]")
		return
	}
	gfxID, err := strconv.Atoi(args[0])
	if err != nil || gfxID <= 0 || gfxID > 65535 {
		gmMsg(sess, "\\f3無效的圖檔ID (1-65535)")
		return
	}

	target := player
	if len(args) >= 2 {
		target = deps.World.GetByName(args[1])
		if target == nil {
			gmMsgf(sess, "\\f3找不到玩家: %s", args[1])
			return
		}
	}

	// If already polymorphed, revert first
	if target.TempCharGfx > 0 && deps.Polymorph != nil {
		deps.Polymorph.UndoPoly(target)
	}

	target.TempCharGfx = int32(gfxID)
	target.PolyID = 0 // no equip restrictions for raw GFX change

	// Broadcast S_ChangeShape to self + nearby
	nearby := deps.World.GetNearbyPlayersInShow(target.X, target.Y, target.MapID, 0, target.ShowID)
	for _, viewer := range nearby {
		sendChangeShape(viewer.Session, target.CharID, int32(gfxID), target.CurrentWeapon)
	}

	gmMsgf(sess, "已將 %s 變身為 GFX:%d", target.Name, gfxID)
}

func gmUndoPoly(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	target := player
	if len(args) >= 1 {
		target = deps.World.GetByName(args[0])
		if target == nil {
			gmMsgf(sess, "\\f3找不到玩家: %s", args[0])
			return
		}
	}

	if target.TempCharGfx == 0 {
		gmMsgf(sess, "%s 沒有變身", target.Name)
		return
	}

	if deps.Polymorph != nil {
		deps.Polymorph.UndoPoly(target)
	}
	if target == player {
		gmMsg(sess, "已解除變身")
	} else {
		gmMsgf(sess, "已解除 %s 的變身", target.Name)
	}
}

func gmLoc(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	target := player
	if len(args) >= 1 {
		target = deps.World.GetByName(args[0])
		if target == nil {
			gmMsgf(sess, "\\f3找不到玩家: %s", args[0])
			return
		}
	}
	gmMsgf(sess, "[%s] 座標: (%d, %d)  地圖: %d  朝向: %d",
		target.Name, target.X, target.Y, target.MapID, target.Heading)
}
