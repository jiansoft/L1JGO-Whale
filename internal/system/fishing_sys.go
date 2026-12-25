package system

import (
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// Java: C_ItemUSe.startFishing、FishingTimeController
const (
	fishingBait  int32 = 47103 // 新鮮的餌，每拋一次用掉一個
	fishingScale int32 = 47104 // 閃爍的鱗片，釣到就自動收竿
	fishingReach int32 = 6     // 釣線最遠拋幾格
	fishingExp         = 2     // 釣到東西的經驗，再乘上經驗倍率
	fishingRoll        = 215   // 擲骰的範圍，超過最後一種獎品就是沒釣到

	msgTooHeavy     = 82   // 此物品太重了，所以你無法攜帶。
	msgNoBait       = 1137 // 釣魚需要有餌。
	msgCannotFish   = 1138 // 無法在這個地區使用釣竿。
	msgNoPolyHere   = 1170 // 這裡不可以變身。
	msgNoCatch      = 1517 // 沒有釣到魚。
	msgFishTooHeavy = 1518 // 負重太高的狀態下無法進行釣魚。
	msgCaughtScale  = 1739 // 釣到了閃爍的鱗片，自動釣魚已停止。
	msgItemObtained = 403  // 獲得 %0。
)

// fishingRewards 是釣得到的東西；擲出的數字小於 below 就是它。
var fishingRewards = []struct {
	itemID int32
	below  int
}{
	{41296, 20}, {41297, 40}, {41298, 60}, {41299, 80}, {41300, 100}, // 鯛魚、鮭魚、鱈魚、虎斑帶魚、鮪魚
	{41301, 110}, {41302, 120}, {41303, 130}, {41304, 140}, // 發光的魚
	{41305, 145}, {41306, 150}, {41307, 155}, // 破碎的耳環、戒指、項鍊
	{21051, 160}, {21052, 165}, {21053, 170}, {21054, 175}, {21055, 180}, {21056, 185}, {21140, 190}, {21141, 195}, // 泡水的防具
	{41252, 198}, {46001, 201}, {fishingScale, 204}, // 珍奇的烏龜、河豚、閃爍的鱗片
}

// FishingSystem 處理釣魚邏輯。實作 handler.FishingManager 介面。
type FishingSystem struct {
	deps *handler.Deps
}

// NewFishingSystem 建立釣魚系統。
func NewFishingSystem(deps *handler.Deps) *FishingSystem {
	return &FishingSystem{deps: deps}
}

// StartFishing 把釣線拋到 (x, y)；要在釣魚池、沒有變身、點的是水面，而且有餌。
func (s *FishingSystem) StartFishing(player *world.PlayerInfo, x, y int32) {
	switch {
	case player.Fishing || player.Dead:
		return
	case !handler.IsFishingMap(player.MapID):
		handler.SendServerMessage(player.Session, msgCannotFish)
		return
	case player.TempCharGfx > 0:
		handler.SendServerMessage(player.Session, msgNoPolyHere)
		return
	case !s.inPond(player.MapID, x, y) || chebyshev32(player.X, player.Y, x, y) > fishingReach:
		handler.SendServerMessage(player.Session, msgCannotFish)
		return
	}
	if !s.cast(player) {
		return
	}
	player.Fishing, player.FishX, player.FishY = true, x, y
	handler.BroadcastToPlayers(s.deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, 0, player.ShowID),
		handler.BuildFishingAction(player, x, y))
}

// inPond 檢查這一格和上下左右都是水面。
func (s *FishingSystem) inPond(mapID int16, x, y int32) bool {
	water := s.deps.MapData.IsFishingZone
	return water(mapID, x, y) && water(mapID, x+1, y) && water(mapID, x-1, y) && water(mapID, x, y+1) && water(mapID, x, y-1)
}

// cast 用掉一個餌，10～14 秒後會有結果；沒有餌時回報 false。
func (s *FishingSystem) cast(player *world.PlayerInfo) bool {
	bait := player.Inv.FindByItemID(fishingBait)
	if bait == nil {
		handler.SendServerMessage(player.Session, msgNoBait)
		return false
	}
	s.deps.NpcSvc.ConsumeItem(player.Session, player, bait.ObjectID, 1)
	player.FishingTick = (10 + world.RandInt(5)) * statusTicksPerSec
	return true
}

// StopFishing 收竿。
func (s *FishingSystem) StopFishing(player *world.PlayerInfo) {
	player.Fishing, player.FishX, player.FishY, player.FishingTick = false, 0, 0, 0
	handler.BroadcastVisualUpdate(player.Session, player, s.deps)
}

// Tick 推進釣魚的時間；時間到就看釣到什麼，還有餌就繼續釣。人離開釣點就收竿。
func (s *FishingSystem) Tick(player *world.PlayerInfo) {
	if !player.Fishing {
		return
	}
	if player.Dead || !handler.IsFishingMap(player.MapID) || chebyshev32(player.X, player.Y, player.FishX, player.FishY) > fishingReach {
		s.StopFishing(player)
		return
	}
	if player.FishingTick--; player.FishingTick > 0 {
		return
	}
	if !s.land(player, fishCaught(1+world.RandInt(fishingRoll))) || !s.cast(player) {
		s.StopFishing(player)
	}
}

// land 結算這次釣到的東西，回報能不能繼續釣。
func (s *FishingSystem) land(player *world.PlayerInfo, itemID int32) bool {
	info := s.deps.Items.Get(itemID)
	if info == nil {
		handler.SendServerMessage(player.Session, msgNoCatch)
		return true
	}
	handler.SendServerMessageArgs(player.Session, msgItemObtained, info.Name)
	addExp(player, scaledExp(fishingExp, s.deps.Config.Rates.ExpRate), s.deps)
	if _, ok := s.deps.ItemCreate.GiveItem(player.Session, player, itemID, 1); !ok {
		dropAtFeet(s.deps, player, info)
		return false
	}
	s.deps.ItemFlow.Record(player, reasonFishing, "")
	if itemID == fishingScale {
		handler.SendServerMessage(player.Session, msgCaughtScale)
		return false
	}
	return true
}

// fishCaught 回傳擲出 roll（1～215）時釣到的東西，0=沒釣到。
func fishCaught(roll int) int32 {
	for _, reward := range fishingRewards {
		if roll < reward.below {
			return reward.itemID
		}
	}
	return 0
}

// dropAtFeet 把一個拿不下的新道具放在玩家腳邊。
func dropAtFeet(deps *handler.Deps, player *world.PlayerInfo, info *data.ItemInfo) {
	item := &world.GroundItem{
		ID: world.NextGroundItemID(), ItemID: info.ItemID, Count: 1, Name: info.Name, GrdGfx: info.GrdGfx,
		X: player.X, Y: player.Y, MapID: player.MapID, ShowID: player.ShowID, OwnerID: player.CharID, TTL: groundItemTTL(deps),
	}
	deps.World.AddGroundItem(item)
	for _, viewer := range deps.World.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, 0, player.ShowID) {
		handler.SendDropItem(viewer.Session, item)
	}
}

// tooHeavyMessage 是背不動時的訊息；釣魚時有自己的說法。
func tooHeavyMessage(player *world.PlayerInfo) uint16 {
	if player.Fishing {
		return msgFishTooHeavy
	}
	return msgTooHeavy
}
