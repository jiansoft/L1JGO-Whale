package system

import (
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// maxKarma 是友好度的正負上限（Java: L1Karma.KARMA_RANGE）。
const maxKarma int32 = 15500000

// karmaPoints 是友好度各階段的門檻，最後一個是第 8 階段的終點。
var karmaPoints = []int32{10000, 20000, 100000, 500000, 1500000, 3000000, 5000000, 10000000, maxKarma}

// karmaLevel 回傳友好度階段：炎魔陣營為 1 ~ 8，火焰之影陣營為 -1 ~ -8。
func karmaLevel(karma int32) int32 {
	points, sign := karma, int32(1)
	if karma < 0 {
		points, sign = -karma, -1
	}
	var level int32
	for level < 8 && points >= karmaPoints[level] {
		level++
	}
	return level * sign
}

// karmaPercent 回傳目前階段的進度百分比。
func karmaPercent(karma int32) int32 {
	level := karmaLevel(karma)
	if level == 0 {
		return 0
	}
	if level < 0 {
		level, karma = -level, -karma
	}
	low, high := karmaPoints[level-1], karmaPoints[level]
	return int32(100 * int64(karma-low) / int64(high-low))
}

// addKarma 依倍率增減友好度，寫回角色並更新客戶端顯示。
func addKarma(deps *handler.Deps, player *world.PlayerInfo, base int32) {
	setKarma(player, float64(player.Karma)+float64(base)*karmaRate(deps))
}

// addKillKarma 打倒怪物時增減友好度，歸給最後一擊的玩家；打倒與自己陣營相反的怪物變化量是 5 倍（Java: giveKarma）。
func addKillKarma(deps *handler.Deps, killer *world.PlayerInfo, npcID int32) {
	tmpl := deps.Npcs.Get(npcID)
	if tmpl == nil || tmpl.Karma == 0 {
		return
	}
	karma := tmpl.Karma
	if level := karmaLevel(killer.Karma); level > 0 && karma < 0 || level < 0 && karma > 0 {
		karma *= 5
	}
	addKarma(deps, killer, karma)
}

func karmaRate(deps *handler.Deps) float64 {
	if deps.Config == nil {
		return 1
	}
	return deps.Config.Rates.KarmaRate
}

func setKarma(player *world.PlayerInfo, karma float64) {
	player.Karma = int32(min(max(karma, -float64(maxKarma)), float64(maxKarma)))
	player.Dirty = true
	handler.SendKarma(player.Session, player.Karma)
}
