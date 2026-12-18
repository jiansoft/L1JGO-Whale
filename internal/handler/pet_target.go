package handler

import (
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// msgPickRightTarget 是「請選擇正確的對象」。
const msgPickRightTarget uint16 = 328

// HandleSelectTarget 處理 C_OPCODE_SLAVE_CONTROL（223）：玩家按下寵物的「攻擊指定」後，
// 在畫面上點選目標，客戶端回傳 [D 寵物][C 0][D 目標]。
// Java: C_SelectTarget — 驗證目標後 pet.setMasterTarget(target)。
//
// Go 的寵物 AI 只會攻擊怪物，所以目標是玩家、別人的寵物或召喚獸時一律回覆
// 「請選擇正確的對象」；怪物目標要寵物是攻擊或警戒態勢才採用（Java setMasterTarget 的條件）。
func HandleSelectTarget(sess *net.Session, r *packet.Reader, deps *Deps) {
	if r.Remaining() < 9 {
		return // 封包不完整
	}
	petID := r.ReadD()
	_ = r.ReadC()
	targetID := r.ReadD()

	player := deps.World.GetBySession(sess.ID)
	if player == nil || player.Dead || player.HasTeleport {
		return
	}
	pet := deps.World.GetPet(petID)
	if pet == nil || pet.OwnerCharID != player.CharID || pet.Dead ||
		pet.MapID != player.MapID || pet.ShowID != player.ShowID {
		return
	}

	npc := deps.World.GetNpc(targetID)
	if npc == nil || npc.Dead || npc.Impl != "L1Monster" {
		if (npc != nil && !npc.Dead) || deps.World.GetPet(targetID) != nil ||
			deps.World.GetSummon(targetID) != nil ||
			deps.World.GetByCharID(targetID) != nil {
			SendServerMessage(sess, msgPickRightTarget)
		}
		return
	}
	if npc.MapID != pet.MapID || npc.ShowID != pet.ShowID {
		return
	}
	if pet.Status != world.PetStatusAggressive && pet.Status != world.PetStatusAlert {
		return
	}
	pet.AggroTarget = npc.ID
	pet.AggroPlayerID = 0
}
