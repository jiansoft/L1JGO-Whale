package handler

import (
	"context"
	"strconv"
	"time"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func gmWho(sess *net.Session, deps *Deps) {
	count := 0
	deps.World.AllPlayers(func(p *world.PlayerInfo) {
		count++
		gmMsgf(sess, "  %s (Lv.%d) 位置:(%d,%d) 地圖:%d", p.Name, p.Level, p.X, p.Y, p.MapID)
	})
	gmMsgf(sess, "線上人數: %d", count)
}

func gmGoto(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 1 {
		gmMsg(sess, "\\f3用法: .goto <玩家名>")
		return
	}
	target := deps.World.GetByName(args[0])
	if target == nil {
		gmMsgf(sess, "\\f3找不到玩家: %s", args[0])
		return
	}

	teleportPlayer(sess, player, target.X, target.Y, target.MapID, 5, deps)
	gmMsgf(sess, "已傳送至 %s 身邊 (%d,%d) 地圖:%d", target.Name, target.X, target.Y, target.MapID)
}

func gmRecall(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 1 {
		gmMsg(sess, "\\f3用法: .recall <玩家名>")
		return
	}
	target := deps.World.GetByName(args[0])
	if target == nil {
		gmMsgf(sess, "\\f3找不到玩家: %s", args[0])
		return
	}

	teleportPlayer(target.Session, target, player.X, player.Y, player.MapID, 5, deps)
	gmMsgf(sess, "已召喚 %s 到身邊", target.Name)
	gmMsg(target.Session, "你被GM召喚了")
}

func gmExp(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 1 {
		gmMsg(sess, "\\f3用法: .exp <數值>")
		return
	}
	val, err := strconv.Atoi(args[0])
	if err != nil || val <= 0 {
		gmMsg(sess, "\\f3無效的經驗值")
		return
	}

	deps.Combat.AddExp(player, int32(val))
	gmMsgf(sess, "已獲得 %d 經驗值 (Lv.%d Exp:%d)", val, player.Level, player.Exp)
}

func gmClass(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 1 {
		gmMsg(sess, "\\f3用法: .class <0-6>")
		gmMsg(sess, "  0=王族 1=騎士 2=精靈 3=法師 4=黑暗精靈 5=龍騎士 6=幻術師")
		return
	}
	classType, err := strconv.Atoi(args[0])
	if err != nil || classType < 0 || classType > 6 {
		gmMsg(sess, "\\f3職業必須在 0-6 之間")
		return
	}

	// Update ClassType and ClassID (GFX) — matches Java initial class GFX IDs
	player.ClassType = int16(classType)
	switch classType {
	case 0: // Prince/Princess
		if player.ClassID >= 100 { // female range
			player.ClassID = 100
		} else {
			player.ClassID = 0
		}
	case 1: // Knight
		if player.ClassID >= 100 {
			player.ClassID = 161
		} else {
			player.ClassID = 61
		}
	case 2: // Elf
		if player.ClassID >= 100 {
			player.ClassID = 238
		} else {
			player.ClassID = 138
		}
	case 3: // Wizard
		if player.ClassID >= 100 {
			player.ClassID = 234
		} else {
			player.ClassID = 134
		}
	case 4: // Dark Elf
		if player.ClassID >= 100 {
			player.ClassID = 237
		} else {
			player.ClassID = 137
		}
	case 5: // Dragon Knight
		if player.ClassID >= 100 {
			player.ClassID = 6368
		} else {
			player.ClassID = 6275
		}
	case 6: // Illusionist
		if player.ClassID >= 100 {
			player.ClassID = 6371
		} else {
			player.ClassID = 6278
		}
	}

	// Send visual refresh
	sendPlayerStatus(sess, player)
	broadcastVisualUpdate(sess, player, deps)

	// Re-send own charpack to update appearance
	SendPutObject(sess, player)

	names := []string{"王族", "騎士", "精靈", "法師", "黑暗精靈", "龍騎士", "幻術師"}
	gmMsgf(sess, "職業已變更為: %s", names[classType])
}

func gmSave(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	gmMsg(sess, "正在存檔...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	row := CharacterSaveRow(player)
	if err := deps.CharRepo.SaveCharacter(ctx, row); err != nil {
		gmMsgf(sess, "\\f3存檔失敗: %v", err)
		return
	}
	if err := deps.ItemRepo.SaveInventory(ctx, player.CharID, deps.World.InventoryForSave(player), &player.Equip); err != nil {
		gmMsgf(sess, "\\f3物品存檔失敗: %v", err)
		return
	}
	if err := deps.CharRepo.SaveKnownSpells(ctx, player.Name, player.KnownSpells); err != nil {
		deps.Log.Error("儲存魔法書失敗", zap.Error(err))
	}

	gmMsg(sess, "存檔完成")
}

func gmRez(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	var target *world.PlayerInfo
	if len(args) >= 1 {
		target = deps.World.GetByName(args[0])
		if target == nil {
			gmMsgf(sess, "\\f3找不到玩家: %s", args[0])
			return
		}
	} else {
		target = player
	}

	if !target.Dead {
		gmMsgf(sess, "%s 沒有死亡", target.Name)
		return
	}

	target.Dead = false
	target.HP = target.MaxHP
	target.MP = target.MaxMP

	sendHpUpdate(target.Session, target)
	sendMpUpdate(target.Session, target)
	sendPlayerStatus(target.Session, target)

	// Refresh position
	SendPutObject(target.Session, target)

	nearby := deps.World.GetNearbyPlayersInShow(target.X, target.Y, target.MapID, 0, target.ShowID)
	for _, viewer := range nearby {
		if viewer.SessionID != target.SessionID && viewer.CanSee(target) {
			ShowPlayer(viewer, target, deps.World)
		}
	}

	if target == player {
		gmMsg(sess, "已復活")
	} else {
		gmMsgf(sess, "已復活 %s", target.Name)
		gmMsg(target.Session, "你被GM復活了")
	}
}

func gmShowInfo(sess *net.Session, player *world.PlayerInfo) {
	gmMsgf(sess, "=== %s 角色資訊 ===", player.Name)
	gmMsgf(sess, "等級:%d 職業:%d 經驗:%d", player.Level, player.ClassType, player.Exp)
	gmMsgf(sess, "HP:%d/%d MP:%d/%d AC:%d MR:%d", player.HP, player.MaxHP, player.MP, player.MaxMP, player.AC, player.MR)
	gmMsgf(sess, "STR:%d DEX:%d CON:%d WIS:%d INT:%d CHA:%d", player.Str, player.Dex, player.Con, player.Wis, player.Intel, player.Cha)
	gmMsgf(sess, "位置:(%d,%d) 地圖:%d 朝向:%d", player.X, player.Y, player.MapID, player.Heading)
	gmMsgf(sess, "命中:%d 傷害:%d 弓命中:%d 弓傷害:%d", player.HitMod, player.DmgMod, player.BowHitMod, player.BowDmgMod)
	gmMsgf(sess, "SP:%d HPR:%d MPR:%d Dodge:%d", player.SP, player.HPR, player.MPR, player.Dodge)
	gmMsgf(sess, "火抗:%d 水抗:%d 風抗:%d 地抗:%d", player.FireRes, player.WaterRes, player.WindRes, player.EarthRes)
	gmMsgf(sess, "背包物品: %d/%d", player.Inv.Size(), world.MaxInventorySize)
}

// calcBaseHPMP estimates HP/MP for a given level using the Go formulas.
func calcBaseHPMP(classType, level, con, wis int16, deps *Deps) (int32, int32) {
	// 取得建立角色時的初始 HP/MP
	initHP := int32(deps.Scripting.CalcInitHP(int(classType), int(con)))
	initMP := int32(deps.Scripting.CalcInitMP(int(classType), int(wis)))

	baseHP := initHP
	baseMP := initMP
	for lv := int16(2); lv <= level; lv++ {
		result := deps.Scripting.CalcLevelUp(int(classType), int(con), int(wis))
		baseHP += int32(result.HP)
		baseMP += int32(result.MP)
	}

	return baseHP, baseMP
}
