package handler

import (
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// msgPickRightTarget 是「請選擇正確的對象」。
const msgPickRightTarget uint16 = 328

// petTarget 是玩家替寵物點選的對象。
type petTarget struct {
	x, y       int32
	mapID      int16
	showID     int32
	masterID   int32 // 玩家自己的 CharID，或寵物、召喚獸主人的 CharID；怪物是 0
	attackable bool
}

func findPetTarget(ws *world.State, id int32) (petTarget, bool) {
	if npc := ws.GetNpc(id); npc != nil {
		return petTarget{npc.X, npc.Y, npc.MapID, npc.ShowID, 0, npc.Impl == "L1Monster"}, !npc.Dead
	}
	if p := ws.GetByCharID(id); p != nil {
		return petTarget{p.X, p.Y, p.MapID, p.ShowID, p.CharID, !p.Dead}, true
	}
	if pet := ws.GetPet(id); pet != nil {
		return petTarget{pet.X, pet.Y, pet.MapID, pet.ShowID, pet.OwnerCharID, !pet.Dead}, true
	}
	if sum := ws.GetSummon(id); sum != nil {
		return petTarget{sum.X, sum.Y, sum.MapID, sum.ShowID, sum.OwnerCharID, !sum.Dead}, true
	}
	return petTarget{}, false
}

// HandleSelectTarget 處理 C_OPCODE_SLAVE_CONTROL（223）：玩家按下寵物的「攻擊指定」後，
// 在畫面上點選目標，客戶端回傳 [D 寵物][C 0][D 目標]。
// Java: C_SelectTarget — 驗證目標後 pet.setMasterTarget(target)。
//
// 可以指定怪物、其他玩家、別人的寵物與召喚獸；指定自己人，或與玩家互打時有一方在安全區，
// 會回覆「請選擇正確的對象」。寵物要是攻擊或警戒態勢才會採用（Java setMasterTarget 的條件）。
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

	target, ok := findPetTarget(deps.World, targetID)
	if !ok {
		return
	}
	safe := deps.MapData != nil &&
		(deps.MapData.IsSafetyZone(pet.MapID, pet.X, pet.Y) || deps.MapData.IsSafetyZone(target.mapID, target.x, target.y))
	if !target.attackable || target.masterID == player.CharID || target.masterID != 0 && safe {
		SendServerMessage(sess, msgPickRightTarget)
		return
	}
	if target.mapID != pet.MapID || target.showID != pet.ShowID {
		return
	}
	if pet.Status == world.PetStatusAggressive || pet.Status == world.PetStatusAlert {
		pet.AggroTarget = targetID
	}
}
