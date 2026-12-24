package handler

// 鬼屋副本（幽靈之家）— handler 層薄封裝。
// Java 參考：L1HauntedHouse.java、L1FieldObjectInstance.java、C_NPCAction.java
//
// 流程：
//   NPC 80085 動作 "ent" → enterHauntedHouse（驗證 + 加入）
//   NPC 81171 被點擊（C_Attack） → onHauntedHouseGoal（終點判定）
//   計時器由 system/hauntedhouse_sys.go 驅動

import (
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// enterHauntedHouse 嘗試讓玩家加入鬼屋副本。
// 由 HandleNpcAction "ent" + NPC 80085 觸發。
func enterHauntedHouse(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	if deps.HauntedHouse == nil {
		return
	}
	deps.HauntedHouse.AddMember(sess, player)
}
