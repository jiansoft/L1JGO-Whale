package handler

// pet_keeper.go — 寵物保管所：寄放與領取寵物（Java: C_NPCAction depositnpc、withdrawnpc，C_Result 類型 12）。

import (
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// PetWithdrawFee 是向寵物保管所領取一隻寵物的費用。
const PetWithdrawFee int32 = 115

// petKeeperPages 是寵物保管所的對話頁，頁面上有一欄要填費用。
var petKeeperPages = map[string]bool{
	"almon1": true, "alri1": true, "berik1": true, "burz1": true, "cobb1": true, "cove1": true,
	"dick1": true, "ellan1": true, "hans1": true, "johnson1": true, "kevin1": true, "leonard1": true,
	"marbin1": true, "mild1": true, "pau1": true, "rostin1": true,
}

// PetListEntry 是領取清單上的一隻寵物。
type PetListEntry struct {
	Collar *world.InvItem
	Name   string // 要看得出是哪一隻寵物
}

// SendPetList 開啟領取寵物的視窗，格式和倉庫清單相同、類型是 12（Java: S_PetList）。
func SendPetList(sess *net.Session, npcObjID int32, pets []PetListEntry) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_RETRIEVE_LIST)
	w.WriteD(npcObjID)
	w.WriteH(uint16(len(pets)))
	w.WriteC(12)
	for _, p := range pets {
		w.WriteD(p.Collar.ObjectID)
		w.WriteC(0)
		w.WriteH(uint16(p.Collar.InvGfx))
		w.WriteC(p.Collar.Bless)
		w.WriteD(1)
		w.WriteC(1) // 已鑑定
		w.WriteS(p.Name)
	}
	w.WriteD(PetWithdrawFee)
	sess.Send(w.Bytes())
}

// handlePetWithdraw 解析領取清單的回應，每一項是 [D 項圈][D 數量]。
func handlePetWithdraw(sess *net.Session, r *packet.Reader, count int, player *world.PlayerInfo, npc *world.NpcInfo, deps *Deps) {
	if deps.PetLife == nil || count > 100 || npc.MapID != player.MapID || npc.ShowID != player.ShowID ||
		chebyshevDist(player.X, player.Y, npc.X, npc.Y) > 5 {
		return
	}
	cancelTradeIfActive(player, deps)
	collars := make([]int32, 0, count)
	for range count {
		collar, qty := r.ReadD(), r.ReadD()
		if qty > 0 {
			collars = append(collars, collar)
		}
	}
	deps.PetLife.WithdrawPets(sess, player, collars)
}
