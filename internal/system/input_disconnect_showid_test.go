package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

func TestInputCleanupCompanionsBroadcastsOnlySameShowLikeJava(t *testing.T) {
	ws := world.NewState()
	owner := addSkillTestPlayer(ws, &world.PlayerInfo{
		CharID:    9101,
		Name:      "owner",
		X:         100,
		Y:         100,
		MapID:     900,
		ShowID:    77,
		SessionID: 1,
		Session:   newSkillTestSession(t, 1),
	})
	sameShow := addSkillTestPlayer(ws, &world.PlayerInfo{
		CharID:    9102,
		Name:      "same",
		X:         101,
		Y:         100,
		MapID:     900,
		ShowID:    77,
		SessionID: 2,
		Session:   newSkillTestSession(t, 2),
	})
	otherShow := addSkillTestPlayer(ws, &world.PlayerInfo{
		CharID:    9103,
		Name:      "other",
		X:         102,
		Y:         100,
		MapID:     900,
		ShowID:    88,
		SessionID: 3,
		Session:   newSkillTestSession(t, 3),
	})

	ids := []int32{9201, 9202, 9203, 9204, 9205}
	ws.AddSummon(&world.SummonInfo{
		ID:          ids[0],
		OwnerCharID: owner.CharID,
		X:           100,
		Y:           100,
		MapID:       900,
		ShowID:      owner.ShowID,
	})
	ws.AddDoll(&world.DollInfo{
		ID:          ids[1],
		OwnerCharID: owner.CharID,
		X:           100,
		Y:           100,
		MapID:       900,
		ShowID:      owner.ShowID,
	})
	ws.AddHierarch(&world.HierarchInfo{
		ID:          ids[2],
		OwnerCharID: owner.CharID,
		X:           100,
		Y:           100,
		MapID:       900,
		ShowID:      owner.ShowID,
	})
	ws.AddPet(&world.PetInfo{
		ID:          ids[3],
		OwnerCharID: owner.CharID,
		X:           100,
		Y:           100,
		MapID:       900,
		ShowID:      owner.ShowID,
	})
	ws.AddFollower(&world.FollowerInfo{
		ID:          ids[4],
		OwnerCharID: owner.CharID,
		X:           100,
		Y:           100,
		MapID:       900,
		ShowID:      owner.ShowID,
	})

	sys := &InputSystem{worldState: ws}
	sys.cleanupCompanions(owner)

	samePackets := drainSkillTestPackets(sameShow.Session)
	otherPackets := drainSkillTestPackets(otherShow.Session)
	for _, id := range ids {
		if !hasRemoveObjectPacket(samePackets, id) {
			t.Fatalf("同 ShowID 玩家應收到斷線 companion %d 移除封包", id)
		}
		if hasRemoveObjectPacket(otherPackets, id) {
			t.Fatalf("yiwei companion deleteMe/broadcastPacketAll 受 ShowID 約束，不同 ShowID 玩家不應收到斷線 companion %d 移除封包", id)
		}
	}
}

func TestInputCleanupFollowerReleasesOriginalNpc(t *testing.T) {
	ws := world.NewState()
	owner := addSkillTestPlayer(ws, &world.PlayerInfo{CharID: 9301, X: 100, Y: 100, MapID: 900, SessionID: 11, Session: newSkillTestSession(t, 11)})
	orig := &world.NpcInfo{ID: 9400, Dead: true}
	ws.AddFollower(&world.FollowerInfo{ID: 9401, OwnerCharID: owner.CharID, Orig: orig, X: 100, Y: 100, MapID: 900})

	(&InputSystem{worldState: ws}).cleanupCompanions(owner)

	if ws.GetFollower(9401) != nil || orig.RespawnTimer != 1 {
		t.Fatalf("主人斷線後跟隨者應離隊並讓原 NPC 回到原位，計時=%d", orig.RespawnTimer)
	}
}

func TestInputDisconnectRemoveObjectBroadcastsOnlySameShowLikeJava(t *testing.T) {
	ws := world.NewState()
	player := addSkillTestPlayer(ws, &world.PlayerInfo{
		CharID:    9501,
		Name:      "leaver",
		X:         100,
		Y:         100,
		MapID:     900,
		ShowID:    77,
		SessionID: 21,
		Session:   newSkillTestSession(t, 21),
	})
	sameShow := addSkillTestPlayer(ws, &world.PlayerInfo{
		CharID:    9502,
		Name:      "same",
		X:         101,
		Y:         100,
		MapID:     900,
		ShowID:    77,
		SessionID: 22,
		Session:   newSkillTestSession(t, 22),
	})
	otherShow := addSkillTestPlayer(ws, &world.PlayerInfo{
		CharID:    9503,
		Name:      "other",
		X:         101,
		Y:         100,
		MapID:     900,
		ShowID:    88,
		SessionID: 23,
		Session:   newSkillTestSession(t, 23),
	})

	broadcastDisconnectRemoveObject(player, ws, player.SessionID)

	if !hasRemoveObjectPacket(drainSkillTestPackets(sameShow.Session), player.CharID) {
		t.Fatalf("同 ShowID 玩家應收到斷線玩家移除封包")
	}
	if hasRemoveObjectPacket(drainSkillTestPackets(otherShow.Session), player.CharID) {
		t.Fatalf("yiwei logout/getRecognizePlayer 受 ShowID 約束，不同 ShowID 玩家不應收到斷線玩家移除封包")
	}
}
