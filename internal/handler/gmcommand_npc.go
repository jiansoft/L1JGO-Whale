package handler

import (
	"math/rand"
	"strconv"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

func gmSpawn(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 1 {
		gmMsg(sess, "\\f3用法: .spawn <npcID> [數量]")
		return
	}
	npcID, err := strconv.Atoi(args[0])
	if err != nil {
		gmMsg(sess, "\\f3無效的NPC ID")
		return
	}
	count := 1
	if len(args) >= 2 {
		c, err := strconv.Atoi(args[1])
		if err == nil && c > 0 && c <= 50 {
			count = c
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

	for i := 0; i < count; i++ {
		// Spawn near player with slight random offset
		x := player.X + int32(rand.Intn(5)) - 2
		y := player.Y + int32(rand.Intn(5)) - 2

		atkSpeed := tmpl.AtkSpeed
		moveSpeed := tmpl.PassiveSpeed
		if deps.SprTable != nil {
			gfx := int(tmpl.GfxID)
			if tmpl.AtkSpeed != 0 {
				if v := deps.SprTable.GetAttackSpeed(gfx, data.ActAttack); v > 0 {
					atkSpeed = int16(v)
				}
			}
			if tmpl.PassiveSpeed != 0 {
				if v := deps.SprTable.GetMoveSpeed(gfx, data.ActWalk); v > 0 {
					moveSpeed = int16(v)
				}
			}
		}

		npc := &world.NpcInfo{
			ID:                world.NextNpcID(),
			NpcID:             tmpl.NpcID,
			Impl:              tmpl.Impl,
			GfxID:             tmpl.GfxID,
			Name:              tmpl.Name,
			NameID:            tmpl.NameID,
			Level:             tmpl.Level,
			X:                 x,
			Y:                 y,
			MapID:             player.MapID,
			Heading:           int16(rand.Intn(8)),
			HP:                tmpl.HP,
			MaxHP:             tmpl.HP,
			MP:                tmpl.MP,
			MaxMP:             tmpl.MP,
			AC:                tmpl.AC,
			STR:               tmpl.STR,
			DEX:               tmpl.DEX,
			Intel:             tmpl.INT,
			Exp:               tmpl.Exp,
			Lawful:            tmpl.Lawful,
			Size:              tmpl.Size,
			MR:                tmpl.MR,
			Undead:            tmpl.Undead,
			UndeadType:        tmpl.UndeadType,
			TurnUndeadable:    tmpl.EffectiveTurnUndeadable(),
			TurnUndeadableSet: true,
			Hard:              tmpl.Hard,
			Agro:              tmpl.Agro,
			Family:            tmpl.Family,
			AgroFamily:        tmpl.AgroFamily,
			AtkDmg:            int32(tmpl.Level) + int32(tmpl.STR)/3,
			Ranged:            tmpl.Ranged,
			AtkSpeed:          atkSpeed,
			AtkMagicSpeed:     tmpl.AtkMagicSpeed,
			SubMagicSpeed:     tmpl.SubMagicSpeed,
			MoveSpeed:         moveSpeed,
			PoisonAtk:         tmpl.PoisonAtk,
			FireRes:           tmpl.FireRes,
			WaterRes:          tmpl.WaterRes,
			WindRes:           tmpl.WindRes,
			EarthRes:          tmpl.EarthRes,
			WeakAttr:          tmpl.WeakAttr,
			WeaponRequired:    tmpl.WeaponRequired,
			SpawnX:            x,
			SpawnY:            y,
			SpawnMapID:        player.MapID,
			ShowID:            player.ShowID, // 召喚在 GM 所在的副本
			RespawnDelay:      0,             // GM-spawned: no respawn
			Summoned:          true,
		}
		deps.World.AddNpc(npc)

		// Broadcast to nearby players
		nearby := deps.World.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
		for _, viewer := range nearby {
			SendNpcPack(viewer.Session, npc)
		}
	}

	gmMsgf(sess, "已召喚 %s (ID:%d) x%d", tmpl.Name, npcID, count)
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
