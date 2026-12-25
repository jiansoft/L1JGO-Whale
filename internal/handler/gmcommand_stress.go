package handler

import (
	"math/rand"
	"strconv"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// gmStressTest 一次生成大量怪物用於壓力測試。
// 用法: .stresstest <npcID> [數量] [半徑]
// 怪物分散在玩家周圍，不會重生（關服即消失）。
func gmStressTest(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 1 {
		gmMsg(sess, "\\f3用法: .stresstest <npcID> [數量] [半徑]")
		return
	}

	npcID, err := strconv.Atoi(args[0])
	if err != nil {
		gmMsg(sess, "\\f3無效的NPC ID")
		return
	}

	count := 10000
	if len(args) >= 2 {
		if c, err := strconv.Atoi(args[1]); err == nil && c > 0 {
			if c > 10000 {
				c = 10000
			}
			count = c
		}
	}

	radius := int32(50)
	if len(args) >= 3 {
		if r, err := strconv.Atoi(args[2]); err == nil && r > 0 {
			if r > 100 {
				r = 100
			}
			radius = int32(r)
		}
	}

	if deps.Npcs == nil {
		gmMsg(sess, "\\f3NPC模板未載入")
		return
	}
	tmpl := deps.Npcs.Get(int32(npcID))
	if tmpl == nil {
		gmMsgf(sess, "\\f3找不到NPC模板: %d", npcID)
		return
	}

	gmMsgf(sess, "開始生成 %d 隻 %s（半徑 %d 格）...", count, tmpl.Name, radius)

	spawned := 0
	for i := 0; i < count; i++ {
		x := player.X + int32(rand.Intn(int(radius*2+1))) - radius
		y := player.Y + int32(rand.Intn(int(radius*2+1))) - radius

		// 可行走性檢查（最多重試 3 次）
		if deps.MapData != nil {
			ok := deps.MapData.IsPassablePoint(player.MapID, x, y)
			for retry := 0; !ok && retry < 3; retry++ {
				x = player.X + int32(rand.Intn(int(radius*2+1))) - radius
				y = player.Y + int32(rand.Intn(int(radius*2+1))) - radius
				ok = deps.MapData.IsPassablePoint(player.MapID, x, y)
			}
			if !ok {
				continue
			}
		}

		npc := world.NewNpc(tmpl, x, y, player.MapID, int16(rand.Intn(8)), deps.SprTable)
		npc.Summoned, npc.StressTest = true, true // 不重生，清掉後從世界移除
		deps.World.AddNpc(npc)
		spawned++
	}

	gmMsgf(sess, "壓力測試完成：已生成 %d 隻 %s（半徑 %d 格）", spawned, tmpl.Name, radius)
	gmMsg(sess, "走動即可看到怪物，使用 .cleartest 清除")
}

// gmClearTest 清除所有壓力測試用怪物。
func gmClearTest(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	removed := 0
	for _, npc := range deps.World.NpcList() {
		if npc.Dead || !npc.StressTest {
			continue
		}
		npc.HP = 0
		npc.Dead = true
		deps.World.NpcDied(npc)
		npc.DeleteTimer = 1 // 下一 tick 由 NpcRespawnSystem 廣播 RemoveObject
		removed++
	}
	gmMsgf(sess, "已清除 %d 隻測試怪物", removed)
}
