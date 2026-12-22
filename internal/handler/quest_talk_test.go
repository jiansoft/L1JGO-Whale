package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 點擊任務 NPC 依任務進度顯示不同的對話頁。
func TestQuestTalkFollowsProgress(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.X, p.Y, p.MapID, p.ClassType, p.Level = 33000, 33000, 4, 1, 52
	const npcObj = int32(900)
	deps.World.AddNpc(&world.NpcInfo{ID: npcObj, NpcID: 71092, X: 33001, Y: 33000, MapID: 4, HP: 10, MaxHP: 10})
	talk := func(target int32) [][]byte {
		handler.HandleNpcTalk(sess, request(target), deps)
		return drain(sess)
	}

	if !contains(talk(npcObj), packet.S_OPCODE_HYPERTEXT, []byte("searcherk4\x00")) {
		t.Fatal("還沒接到任務時應拒絕")
	}
	p.SetQuestStep(3, 4)
	if !contains(talk(npcObj), packet.S_OPCODE_HYPERTEXT, []byte("searcherk1\x00")) {
		t.Fatal("45 級試煉第 4 步應可帶走調查員")
	}

	handler.HandleNpcAction(sess, request(npcObj, "start"), deps)
	f := deps.World.GetFollowerByOwner(p.CharID)
	if f == nil {
		t.Fatal("調查員應跟著玩家走")
	}
	drain(sess)
	if !contains(talk(f.ID), packet.S_OPCODE_HYPERTEXT, []byte("searcherk2\x00")) {
		t.Fatal("點擊自己帶的人應顯示專用對話")
	}
}

// 把材料交給需要的怪物，不必是可馴服的種類。
func TestGiveQuestMaterialToMonster(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.X, p.Y, p.MapID = 33000, 33000, 4
	npc := &world.NpcInfo{ID: 900, NpcID: 81069, X: 33001, Y: 33000, MapID: 4, HP: 10, MaxHP: 10}
	deps.World.AddNpc(npc)
	breath := give(t, deps, p, 40032, 2)
	handler.HandleGiveItem(sess, request(npc.ID, uint16(33001), uint16(33000), breath.ObjectID, int32(1)), deps)
	if total(p, 40032) != 1 || npc.Fed[40542] != 1 {
		t.Fatalf("變形怪應吃下伊娃的祝福並產生血：%v", npc.Fed)
	}
	drain(sess)
}
