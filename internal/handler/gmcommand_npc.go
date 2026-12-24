package handler

import (
	"math/rand"
	"slices"
	"strconv"
	"strings"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

func gmSpawn(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	name, count, ok := parseNpcCount(args)
	if !ok {
		gmMsg(sess, "\\f3用法: .spawn <npcID|名稱> [數量 1~50]")
		return
	}
	tmpl := gmFindNpc(sess, name, deps)
	if tmpl == nil {
		return
	}

	for i := 0; i < count; i++ {
		// Spawn near player with slight random offset
		x := player.X + int32(rand.Intn(5)) - 2
		y := player.Y + int32(rand.Intn(5)) - 2

		npc := world.NewNpc(tmpl, x, y, player.MapID, int16(rand.Intn(8)), deps.SprTable)
		npc.ShowID = player.ShowID // 召喚在 GM 所在的副本
		npc.Summoned = true
		deps.World.AddNpc(npc)

		// Broadcast to nearby players
		nearby := deps.World.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
		for _, viewer := range nearby {
			SendNpcPack(viewer.Session, npc)
		}
	}

	gmMsgf(sess, "已召喚 %s (ID:%d) x%d", tmpl.Name, tmpl.NpcID, count)
}

func gmKill(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	// Kill nearby NPCs within 3 tiles
	nearby := deps.World.GetNearbyNpcsInShow(player.X, player.Y, player.MapID, player.ShowID)
	killed := 0
	for _, npc := range nearby {
		if npc.Dead {
			continue
		}
		dx := player.X - npc.X
		dy := player.Y - npc.Y
		if dx < 0 {
			dx = -dx
		}
		if dy < 0 {
			dy = -dy
		}
		dist := dx
		if dy > dist {
			dist = dy
		}
		if dist <= 3 {
			npc.HP = 0
			npc.Dead = true
			deps.World.NpcDied(npc)
			viewers := deps.World.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
			for _, v := range viewers {
				sendActionGfx(v.Session, npc.ID, 8)
				SendNpcDeadPack(v.Session, npc)
			}
			npc.DeleteTimer = 50 // 10 seconds for death animation
			if npc.RespawnDelay > 0 {
				npc.RespawnTimer = npc.RespawnDelay * 5
			}
			killed++
		}
	}
	gmMsgf(sess, "已擊殺 %d 個NPC", killed)
}

func gmKillAll(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	nearby := deps.World.GetNearbyNpcsInShow(player.X, player.Y, player.MapID, player.ShowID)
	killed := 0
	for _, npc := range nearby {
		if npc.Dead {
			continue
		}
		npc.HP = 0
		npc.Dead = true
		deps.World.NpcDied(npc)
		viewers := deps.World.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
		for _, v := range viewers {
			sendActionGfx(v.Session, npc.ID, 8)
			SendNpcDeadPack(v.Session, npc)
		}
		npc.DeleteTimer = 50 // 10 seconds for death animation
		if npc.RespawnDelay > 0 {
			npc.RespawnTimer = npc.RespawnDelay * 5
		}
		killed++
	}
	gmMsgf(sess, "已擊殺附近 %d 個NPC", killed)
}

// maxNpcCandidates 是名稱對到多種 NPC 時列出的筆數。
const maxNpcCandidates = 10

// gmFindNpcs 用編號或名稱找 NPC；名稱可以對到多個同名的編號。找不到或對到不同名稱時告訴 GM 並回傳 nil。
func gmFindNpcs(sess *net.Session, arg string, deps *Deps) []*data.NpcTemplate {
	if deps.Npcs == nil {
		gmMsg(sess, "\\f3NPC模板未載入")
		return nil
	}
	if id, err := strconv.ParseInt(arg, 10, 32); err == nil {
		if tmpl := deps.Npcs.Get(int32(id)); tmpl != nil {
			return []*data.NpcTemplate{tmpl}
		}
		gmMsgf(sess, "\\f3找不到NPC模板: %d", id)
		return nil
	}
	found := deps.Npcs.FindByName(arg)
	if len(found) == 0 {
		gmMsgf(sess, "\\f3找不到NPC: %s", arg)
		return nil
	}
	if slices.ContainsFunc(found, func(n *data.NpcTemplate) bool { return n.Name != found[0].Name }) {
		gmListNpcs(sess, found)
		return nil
	}
	return found
}

// gmFindNpc 用編號或名稱找出唯一的 NPC；有多個同名編號時列出來讓 GM 選。
func gmFindNpc(sess *net.Session, arg string, deps *Deps) *data.NpcTemplate {
	found := gmFindNpcs(sess, arg, deps)
	switch len(found) {
	case 0:
		return nil
	case 1:
		return found[0]
	}
	gmListNpcs(sess, found)
	return nil
}

func gmListNpcs(sess *net.Session, found []*data.NpcTemplate) {
	gmMsgf(sess, "\\f3找到 %d 筆，請改用編號或更精確的名稱：", len(found))
	for _, n := range found[:min(len(found), maxNpcCandidates)] {
		gmMsgf(sess, "  %s (id=%d, Lv.%d)", n.Name, n.NpcID, n.Level)
	}
}

// MaxNpcsPerCommand 是一次指令最多召喚的數量。
const MaxNpcsPerCommand = 50

// parseNpcCount 解析「<編號|名稱> [數量]」；沒有寫數量時是 1，數量不在 1～50 時回傳 false。
func parseNpcCount(args []string) (npc string, count int, ok bool) {
	count = 1
	if last := len(args) - 1; last > 0 {
		if n, err := strconv.Atoi(args[last]); err == nil {
			args, count = args[:last], n
		}
	}
	return strings.Join(args, " "), count, len(args) > 0 && count >= 1 && count <= MaxNpcsPerCommand
}

// gmSummon 召喚怪物當自己的隨從，一小時後消失，不佔魅力（Java: L1Summon）。
func gmSummon(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	name, count, ok := parseNpcCount(args)
	if !ok {
		gmMsg(sess, "\\f3用法: .summon <npcID|名稱> [數量 1~50]")
		return
	}
	tmpl := gmFindNpc(sess, name, deps)
	if tmpl == nil {
		return
	}
	deps.Summon.SummonFollowers(sess, player, tmpl, count)
	gmMsgf(sess, "%s(ID:%d) (%d) 召喚了。", tmpl.Name, tmpl.NpcID, count)
}

// gmToSpawn 傳送到怪物的重生點；沒有參數或「+」到下一個，「-」回上一個（Java: L1ToSpawn，改用怪物編號或名稱找）。
func gmToSpawn(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	arg := strings.Join(args, " ")
	switch arg {
	case "", "+":
		player.SpawnTourIndex++
	case "-":
		player.SpawnTourIndex--
	default:
		npcs := gmFindNpcs(sess, arg, deps)
		if npcs == nil {
			return
		}
		tour := slices.DeleteFunc(slices.Clone(deps.Spawns), func(sp data.SpawnEntry) bool {
			return sp.Count <= 0 || !slices.ContainsFunc(npcs, func(n *data.NpcTemplate) bool { return n.NpcID == sp.NpcID })
		})
		if len(tour) == 0 {
			gmMsgf(sess, "\\f3%s 沒有重生點", npcs[0].Name)
			return
		}
		player.SpawnTour, player.SpawnTourIndex = tour, 0
	}
	total := len(player.SpawnTour)
	if total == 0 {
		player.SpawnTourIndex = 0
		gmMsg(sess, "\\f3用法: .tospawn <npcID|名稱>，之後用 .tospawn + 或 - 換下一個、上一個重生點")
		return
	}
	player.SpawnTourIndex = (player.SpawnTourIndex + total) % total
	spot := player.SpawnTour[player.SpawnTourIndex]
	x, y := passableNear(deps, spot.MapID, spot.X, spot.Y)
	teleportPlayer(sess, player, x, y, spot.MapID, 5, deps)
	name := strconv.Itoa(int(spot.NpcID))
	if tmpl := deps.Npcs.Get(spot.NpcID); tmpl != nil {
		name = tmpl.Name
	}
	gmMsgf(sess, "%s(ID:%d) 第 %d/%d 個重生點 (%d,%d) 地圖:%d，共 %d 隻", name, spot.NpcID,
		player.SpawnTourIndex+1, total, spot.X, spot.Y, spot.MapID, spot.Count)
}
