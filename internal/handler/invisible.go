package handler

import "github.com/l1jgo/server/internal/world"

// broadcastFrom 把 p 的移動、轉向送給附近看得到 p 的玩家。
func broadcastFrom(ws *world.State, p *world.PlayerInfo, data []byte) {
	ws.EachNearbyInShow(p.X, p.Y, p.MapID, p.SessionID, p.ShowID, func(viewer *world.PlayerInfo) {
		if viewer.CanSee(p) {
			viewer.Session.Send(data)
		}
	})
}

// speakerID 是聊天封包裡的說話者；隱身時送 0，免得從頭上的文字洩漏位置（Java: S_ChatPacket）。
func speakerID(p *world.PlayerInfo) int32 {
	if p.Invisible {
		return 0
	}
	return p.CharID
}

// HideFromOthers 隱身時把角色從附近玩家的畫面移除，看得到隱身的 GM 除外（Java: broadcastPacketForFindInvis）。
func HideFromOthers(ws *world.State, p *world.PlayerInfo) {
	data := BuildRemoveObject(p.CharID)
	for _, viewer := range ws.GetNearbyPlayersInShow(p.X, p.Y, p.MapID, p.SessionID, p.ShowID) {
		if !viewer.SeesInvisible(p) {
			viewer.Session.Send(data)
		}
	}
}
