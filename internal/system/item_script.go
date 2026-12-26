package system

import (
	"context"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// maxCharacterSlots 是一個帳號最多的角色數。
const maxCharacterSlots = 8

// cursedItemOffset 是受詛咒道具與一般道具的編號差。
const cursedItemOffset = 200000

// UseItemScript 執行道具的腳本或合成，道具沒有設定時回傳 false。
func (s *NpcScriptSystem) UseItemScript(sess *net.Session, player *world.PlayerInfo, item *world.InvItem, info *data.ItemInfo, targetObjID int32) bool {
	script, combines := s.deps.NpcScripts.ForItem(item.ItemID), s.deps.NpcScripts.Combines(item.ItemID)
	if script == nil && combines == nil {
		return false
	}
	if player.Dead || isPlayerItemUseBlocked(sess, player) {
		return true
	}
	run := &scriptRun{s: s, sess: sess, player: player, item: item, target: player.Inv.FindByObjectID(targetObjID)}
	if script == nil {
		run.combine(combines)
		return true
	}
	if wait := delayEffectLeft(item, info); wait > 0 {
		sendItemDelayEffectMessage(sess, item.Name, wait)
		return true
	}
	html := closeHtml
	if run.accepts(script) {
		html = run.node(script, 0)
	}
	if html != nil && html.ID != "" {
		run.show(html)
	}
	if info.DelayEffect > 0 && !run.aborted {
		item.LastUsedAt = time.Now().Unix()
		player.Dirty = true
	}
	return true
}

// delayEffectLeft 是道具還要幾秒才能再次使用。
func delayEffectLeft(item *world.InvItem, info *data.ItemInfo) int64 {
	if info == nil || info.DelayEffect <= 0 || item.LastUsedAt <= 0 {
		return 0
	}
	return max(int64(info.DelayEffect)-(time.Now().Unix()-item.LastUsedAt), 0)
}

// useUp 消耗一個道具。
func (r *scriptRun) useUp(item *world.InvItem) {
	if r.player.Inv.RemoveItem(item.ObjectID, 1) {
		handler.SendRemoveInventoryItem(r.sess, item.ObjectID)
	} else {
		handler.SendItemCountUpdate(r.sess, item)
	}
	r.player.Dirty = true
	handler.SendWeightUpdate(r.sess, r.player)
}

// combine 把道具用在玩家選擇的另一件道具上。
func (r *scriptRun) combine(list []data.ItemCombine) {
	for i := range list {
		c := &list[i]
		if r.target == nil || r.target.ItemID != c.Target || r.target.Equipped {
			continue
		}
		if !hasRoomFor(r.s.deps, r.sess, r.player, []data.NpcScriptItem{{ItemID: c.Result, Amount: 1}}, 1) {
			return
		}
		name := r.target.Name
		ok := c.Chance == 0 || world.RandInt(100) < c.Chance
		if ok || !c.Keep {
			r.useUp(r.target)
		}
		r.useUp(r.item)
		if !ok {
			if c.FailItem {
				name = r.item.Name
			}
			handler.SendServerMessageArgs(r.sess, c.FailMsg, name)
			return
		}
		if c.OkMsg != 0 {
			handler.SendServerMessageArgs(r.sess, c.OkMsg, name)
		}
		if got, given := r.s.deps.ItemCreate.GiveItem(r.sess, r.player, c.Result, 1); given {
			r.announce(got.Name)
		}
		return
	}
	handler.SendServerMessage(r.sess, msgNothingHappened)
}

// itemSpecials 是資料無法描述、由程式處理的效果；回傳 false 代表沒有作用，道具不消耗。
var itemSpecials = map[string]func(*scriptRun) bool{
	"seal":           func(r *scriptRun) bool { return r.seal(true) },
	"unseal":         func(r *scriptRun) bool { return r.seal(false) },
	"uncurse_worn":   func(r *scriptRun) bool { r.uncurse(true); return true },
	"uncurse_all":    func(r *scriptRun) bool { r.uncurse(false); return true },
	"clan_home":      (*scriptRun).clanHome,
	"call_pets":      (*scriptRun).callPets,
	"character_slot": (*scriptRun).addCharacterSlot,
	"teleport_here": func(r *scriptRun) bool { // 受詛咒的瞬間移動卷軸只會傳送到原地
		p := r.player
		handler.TeleportPlayer(r.sess, p, p.X, p.Y, p.MapID, p.Heading, r.s.deps)
		return true
	},
	"poison": func(r *scriptRun) bool {
		applyDamagePoisonToPlayer(r.player, 0, 5, r.s.deps)
		return true
	},
	"drunk": func(r *scriptRun) bool {
		sendLiquorPacket(r.sess, 1)
		return true
	},
}

func (r *scriptRun) special(name string) bool {
	if name == "" {
		return true
	}
	run := itemSpecials[name]
	return run != nil && run(r)
}

// seal 封印或解除封印玩家選擇的道具；封印狀態記在祝福值的最高位元（Java: 128~131）。
func (r *scriptRun) seal(lock bool) bool {
	target := r.target
	if target == nil || target.Bless >= 128 == lock || !canSeal(r.s.deps, target) {
		handler.SendServerMessage(r.sess, msgNothingHappened)
		return false
	}
	target.Bless ^= 128
	r.player.Dirty = true
	handler.SendItemColor(r.sess, target.ObjectID, world.EffectiveBless(target))
	handler.SendItemStatusUpdate(r.sess, target, r.s.deps.Items.Get(target.ItemID))
	return true
}

// uncurse 把受詛咒的道具變回一般道具；wornOnly 時只處理裝備中的。
func (r *scriptRun) uncurse(wornOnly bool) {
	deps, player := r.s.deps, r.player
	for _, it := range player.Inv.Items {
		if it.Bless&^128 != 2 || wornOnly && !it.Equipped {
			continue
		}
		info := deps.Items.Get(it.ItemID - cursedItemOffset)
		if info == nil {
			continue
		}
		it.ItemID, it.Name, it.Bless = info.ItemID, info.Name, it.Bless&128|1
		handler.SendItemStatusUpdate(r.sess, it, info)
		handler.SendItemColor(r.sess, it.ObjectID, world.EffectiveBless(it))
	}
	player.Dirty = true
	handler.RecalcEquipStats(r.sess, player, deps)
	handler.SendServerMessage(r.sess, 155) // 你感覺到似乎有人正在幫助你
}

// castleInside 是各城堡內的傳送點（Java: L1CastleLocation.getCastleLoc）。
var castleInside = map[int32]data.NpcScriptTeleport{
	1: {X: 32731, Y: 32810, MapID: 15},  // 肯特城
	2: {X: 32800, Y: 32277, MapID: 4},   // 妖魔城
	3: {X: 32730, Y: 32814, MapID: 29},  // 風木城
	4: {X: 32724, Y: 32827, MapID: 52},  // 奇岩城
	5: {X: 32568, Y: 32855, MapID: 64},  // 海音城
	6: {X: 32853, Y: 32810, MapID: 66},  // 侏儒城
	7: {X: 32892, Y: 32572, MapID: 300}, // 亞丁城
	8: {X: 32733, Y: 32985, MapID: 330}, // 狄亞得要塞
}

// clanHome 傳送到血盟的城堡或小屋，都沒有時到居住的村莊，也不是居民就與回家卷軸相同；自行消耗道具。
func (r *scriptRun) clanHome() bool {
	deps, player := r.s.deps, r.player
	if !canEscape(deps, player) {
		handler.SendServerMessage(r.sess, 647)
		return false
	}
	var to data.NpcScriptTeleport
	if clan := deps.World.Clans.GetClan(player.ClanID); clan != nil {
		to = castleInside[clan.HasCastle]
		if h := deps.Houses.Get(clan.HasHouse); to.X == 0 && h != nil {
			to = data.NpcScriptTeleport{X: h.HomeX, Y: h.HomeY, MapID: h.MapID}
		}
	}
	if to.X == 0 && player.HomeTownID > 0 {
		to.X, to.Y, to.MapID = townReturn(deps, player.HomeTownID)
	}
	if to.X == 0 {
		deps.ItemUse.UseHomeScroll(r.sess, player, r.item)
		return true
	}
	r.useUp(r.item)
	handler.TeleportPlayer(r.sess, player, to.X, to.Y, to.MapID, 5, deps)
	return true
}

// canEscape 檢查目前地圖能不能用卷軸離開；GM 不受限制（Java: L1Map.isEscapable）。
func canEscape(deps *handler.Deps, player *world.PlayerInfo) bool {
	if player.AccessLevel >= 200 || deps.MapData == nil {
		return true
	}
	info := deps.MapData.GetInfo(player.MapID)
	return info == nil || info.Escapable
}

// callPets 叫寵物回到身邊休息（Java: L1PetInstance.call）。
func (r *scriptRun) callPets() bool {
	for _, pet := range r.s.deps.World.GetPetsByOwner(r.player.CharID) {
		if pet.Dead {
			continue
		}
		pet.Status, pet.AggroTarget = world.PetStatusWhistle, 0
		if pet.Food <= 0 {
			pet.Status = world.PetStatusRest
			petDefies(r.s.deps, pet)
		} else if petType := r.s.deps.PetTypes.Get(pet.NpcID); petType != nil {
			petSay(r.s.deps.World, pet, petType.LevelUpMsgID(int(pet.Level)))
		}
	}
	return true
}

// addCharacterSlot 替帳號增加一個角色欄位。
func (r *scriptRun) addCharacterSlot() bool {
	deps := r.s.deps
	if deps.AccountRepo == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	limit := int16(maxCharacterSlots - deps.Config.Character.DefaultSlots)
	added, err := deps.AccountRepo.AddCharacterSlot(ctx, r.sess.AccountName, limit)
	if err != nil {
		deps.Log.Error("角色欄位寫入失敗", zap.Int32("charID", r.player.CharID), zap.Error(err))
	}
	if !added {
		handler.SendServerMessage(r.sess, msgNothingHappened)
	}
	return added
}
