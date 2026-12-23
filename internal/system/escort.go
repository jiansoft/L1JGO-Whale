package system

import (
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

const (
	escortCheckTicks = 5   // 每秒檢查一次是否抵達
	escortRetryTicks = 50  // 背包放不下獎勵時，隔 10 秒再試
	escortRestTicks  = 300 // 護送完成後，原本的 NPC 隔 60 秒回到原位
)

// startEscort 讓任務 NPC 變成玩家的跟隨者；玩家已經帶著人時不動作（Java: L1QuestInstance.onFinalAction）。
func startEscort(deps *handler.Deps, player *world.PlayerInfo, npc *world.NpcInfo, followerNpcID int32) {
	tmpl := deps.Npcs.Get(followerNpcID)
	if tmpl == nil || npc.Dead || deps.World.GetFollowerByOwner(player.CharID) != nil {
		return
	}
	hideNpc(deps, npc)
	deps.World.AddFollower(&world.FollowerInfo{
		ID: world.NextNpcID(), OwnerCharID: player.CharID, NpcID: followerNpcID, Orig: npc,
		GfxID: tmpl.GfxID, NameID: tmpl.NameID, Name: tmpl.Name, Level: tmpl.Level, HP: tmpl.HP, MaxHP: tmpl.HP,
		X: npc.X, Y: npc.Y, MapID: npc.MapID, ShowID: npc.ShowID, Heading: npc.Heading,
	})
}

// hideNpc 讓 NPC 暫時離開地圖，之後設定 RespawnTimer 就會回到原位。
func hideNpc(deps *handler.Deps, npc *world.NpcInfo) {
	if deps.MapData != nil {
		deps.MapData.SetImpassable(npc.MapID, npc.X, npc.Y, false)
	}
	dropHeldItems(deps, npc)
	npc.Dead = true
	npc.AggroTarget = 0
	ClearHateList(npc)
	StopNpcChat(npc)
	deps.World.NpcDied(npc)
	deps.World.NpcCorpseCleanup(npc)
	npc.DeleteTimer, npc.RespawnTimer = 0, 0
}

// arriveEscort 在跟隨者走到目的地 NPC 附近時給予獎勵，回傳是否完成護送（Java: L1FollowerInstance.noTarget）。
func arriveEscort(deps *handler.Deps, f *world.FollowerInfo, master *world.PlayerInfo) bool {
	escort := deps.NpcScripts.Escort(f.NpcID)
	if escort == nil {
		return false
	}
	if f.ArriveTimer++; f.ArriveTimer < escortCheckTicks {
		return false
	}
	f.ArriveTimer = 0
	for _, npc := range deps.World.GetNearbyNpcsInShow(f.X, f.Y, f.MapID, f.ShowID) {
		if npc.NpcID != escort.To || npc.Dead ||
			chebyshev32(npc.X, npc.Y, f.X, f.Y) > escort.Range || chebyshev32(npc.X, npc.Y, master.X, master.Y) > escort.Range {
			continue
		}
		run := &scriptRun{s: &NpcScriptSystem{deps: deps}, sess: master.Session, player: master, npc: npc}
		run.node(&escort.Arrive, 0)
		if run.aborted {
			f.ArriveTimer = escortCheckTicks - escortRetryTicks
			return false
		}
		return true
	}
	return false
}

// TalkFollower 顯示點擊跟隨者時的對話頁。
func (s *NpcScriptSystem) TalkFollower(player *world.PlayerInfo, f *world.FollowerInfo) {
	escort := s.deps.NpcScripts.Escort(f.NpcID)
	if escort == nil {
		return
	}
	html := escort.OtherHtml
	if f.OwnerCharID == player.CharID {
		html = escort.OwnerHtml
	}
	handler.SendHypertextWithData(player.Session, f.ID, html, nil)
}

// partyTeleport 把附近符合各項條件的玩家各一位送到指定地點；缺任何一位就沒有人移動。
func (r *scriptRun) partyTeleport(members []data.NpcScriptMember) bool {
	if len(members) == 0 {
		return true
	}
	deps := r.s.deps
	nearby := deps.World.GetNearbyPlayersInShow(r.player.X, r.player.Y, r.player.MapID, r.player.SessionID, r.player.ShowID)
	found := make([]*world.PlayerInfo, len(members))
	for i := range members {
		for _, other := range nearby {
			run := &scriptRun{s: r.s, sess: other.Session, player: other, npc: r.npc}
			if !other.Dead && closeTo(other, r.player) && members[i].Accepts(run) {
				found[i] = other
				break
			}
		}
		if found[i] == nil {
			return false
		}
	}
	for i, other := range found {
		t := members[i].Teleport
		handler.TeleportPlayer(other.Session, other, t.X, t.Y, t.MapID, t.Heading, deps)
	}
	return true
}

// clanTeleport 把身邊的血盟成員一起送走。
func (r *scriptRun) clanTeleport(t *data.NpcScriptTeleport) {
	if r.player.ClanID == 0 {
		return
	}
	deps := r.s.deps
	for _, other := range deps.World.GetNearbyPlayersInShow(r.player.X, r.player.Y, r.player.MapID, r.player.SessionID, r.player.ShowID) {
		if other.ClanID == r.player.ClanID && !other.Dead && closeTo(other, r.player) {
			handler.TeleportPlayer(other.Session, other, t.X, t.Y, t.MapID, t.Heading, deps)
		}
	}
}

// closeTo 檢查兩人是否在 3 格內（Java: getVisiblePlayer(player, 3)）。
func closeTo(a, b *world.PlayerInfo) bool {
	return chebyshev32(a.X, a.Y, b.X, b.Y) <= 3
}
