package handler

import (
	"slices"

	"github.com/l1jgo/server/internal/world"
)

// ShowPlayer 讓 viewer 看到剛進入視野的 other：外型，加上隊友血條、擺攤招牌、釣魚的樣子與城主皇冠
// （Java: L1PcInstance.onPerceive）。這些平常只在狀態改變時廣播，不補送的話晚一步走進畫面的人看不到。
func ShowPlayer(viewer, other *world.PlayerInfo, ws *world.State) {
	sess := viewer.Session
	SendPutObject(sess, other)
	if party := ws.Parties.GetParty(viewer.CharID); party != nil && slices.Contains(party.Members, other.CharID) {
		SendHpMeter(sess, other.CharID, int16(world.CalcHPPercent(other.HP, other.MaxHP)))
	}
	switch {
	case other.PrivateShop:
		sess.Send(BuildShopAction(other.CharID, other.ShopChat))
	case other.Fishing && other.MapID == fishingMap: // 釣到一半被傳走的人，狀態要自己點取消才會清掉
		SendFishingAction(sess, other, other.FishX, other.FishY)
	}
	if castleID := lordCastle(other, ws); castleID != 0 {
		SendCastleMaster(sess, castleID, other.CharID)
	}
}

// lordCastle 回傳玩家以盟主身分擁有的城堡，頭上會戴皇冠；不是城主時回傳 0。
func lordCastle(p *world.PlayerInfo, ws *world.State) int32 {
	if p.ClanID == 0 || p.ClassType != 0 {
		return 0
	}
	clan := ws.Clans.GetClan(p.ClanID)
	if clan == nil || clan.LeaderID != p.CharID {
		return 0
	}
	return clan.HasCastle
}

// BroadcastCrown 讓盟主與看得到的人更新皇冠，castleID 是 0 時拿掉（Java: L1CrownInstance.onAction）。
func BroadcastCrown(clan *world.ClanInfo, castleID int32, ws *world.State) {
	lord := ws.GetByCharID(clan.LeaderID)
	if lord == nil || lord.ClassType != 0 {
		return
	}
	BroadcastToPlayers(ws.GetNearbyPlayersInShow(lord.X, lord.Y, lord.MapID, 0, lord.ShowID),
		BuildCastleMaster(castleID, lord.CharID))
}
