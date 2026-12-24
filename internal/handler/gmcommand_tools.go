package handler

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// gmCleaning 清掉地上的道具（Java: L1DeleteGroundItem）。
// 有玩家站在同一格的不清；盟屋內的道具與妖精森林的精靈石不會自動消失，也不清。
func gmCleaning(player *world.PlayerInfo, deps *Deps) {
	swept := deps.World.SweepGroundItems(func(g *world.GroundItem) bool {
		return !g.NoExpire && !slices.ContainsFunc(
			deps.World.GetNearbyPlayersInShow(g.X, g.Y, g.MapID, 0, g.ShowID),
			func(p *world.PlayerInfo) bool { return p.X == g.X && p.Y == g.Y })
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, g := range swept {
		BroadcastToPlayers(deps.World.GetNearbyPlayersInShow(g.X, g.Y, g.MapID, 0, g.ShowID), BuildRemoveObject(g.ID))
		if g.Item == nil || !IsPetCollar(g.ItemID) || deps.PetRepo == nil {
			continue
		}
		// 項圈沒了，寵物資料也不會再用到
		if err := deps.PetRepo.Delete(ctx, g.Item.ObjectID); err != nil {
			deps.Log.Error("清除地上道具時刪除寵物資料失敗", zap.Int32("itemObjID", g.Item.ObjectID), zap.Error(err))
		}
	}
	deps.Log.Info("GM 清除地上道具", zap.String("gm", player.Name), zap.Int("count", len(swept)))
	deps.World.AllPlayers(func(p *world.PlayerInfo) { gmMsg(p.Session, "地上的垃圾被GM清除了。") })
}

// gmPartyRecall 把指定玩家的整個隊伍傳送到 GM 身邊（Java: L1PartyRecall）。
func gmPartyRecall(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) != 1 {
		gmMsg(sess, "\\f3用法: .partyrecall <玩家名>")
		return
	}
	target := deps.World.GetByName(args[0])
	if target == nil {
		gmMsgf(sess, "\\f3找不到玩家: %s", args[0])
		return
	}
	party := deps.World.Parties.GetParty(target.CharID)
	if party == nil {
		gmMsgf(sess, "\\f3%s 沒有隊伍", target.Name)
		return
	}
	x, y := player.X, player.Y+2
	if deps.MapData != nil && !deps.MapData.IsPassablePoint(player.MapID, x, y) {
		y = player.Y
	}
	recalled := 0
	for _, id := range party.Members {
		member := deps.World.GetByCharID(id)
		if member == nil || member == player {
			continue
		}
		teleportPlayer(member.Session, member, x, y, player.MapID, 5, deps)
		gmMsg(member.Session, "您被傳喚到GM身邊。")
		recalled++
	}
	gmMsgf(sess, "已召喚 %s 的隊伍，共 %d 人", target.Name, recalled)
}

// gmToggle 處理 on/off 開關；畫面由 VisibilitySystem 更新。
func gmToggle(sess *net.Session, args []string, cmd, name string, flag *bool) {
	switch {
	case len(args) == 1 && strings.EqualFold(args[0], "on"):
		*flag = true
		gmMsg(sess, name+"：開啟")
	case len(args) == 1 && strings.EqualFold(args[0], "off"):
		*flag = false
		gmMsg(sess, name+"：關閉")
	default:
		gmMsgf(sess, "\\f3用法: .%s on|off", cmd)
	}
}

// passableNear 找離 (x, y) 最近、可以站的格子，10 格內都沒有就用原來的位置。
func passableNear(deps *Deps, mapID int16, x, y int32) (int32, int32) {
	if deps.MapData == nil {
		return x, y
	}
	const maxRange = 10
	bestX, bestY, best := x, y, int32(math.MaxInt32)
	for dx := int32(-maxRange); dx <= maxRange; dx++ {
		for dy := int32(-maxRange); dy <= maxRange; dy++ {
			if dist := dx*dx + dy*dy; dist < best && deps.MapData.IsPassablePoint(mapID, x+dx, y+dy) {
				bestX, bestY, best = x+dx, y+dy, dist
			}
		}
	}
	return bestX, bestY
}
