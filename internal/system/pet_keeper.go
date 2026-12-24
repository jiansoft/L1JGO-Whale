package system

// pet_keeper.go — 寵物保管所：寄放與領取寵物（Java: C_NPCAction depositnpc、withdrawnpc，C_Result 類型 12）。

import (
	"context"
	"fmt"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// DepositPets 把身邊的寵物全部收回項圈。
func (s *PetSystem) DepositPets(player *world.PlayerInfo) {
	for _, pet := range s.deps.World.GetPetsByOwner(player.CharID) {
		s.CollectPet(pet, player)
	}
}

// OpenPetList 列出還沒帶在身邊的寵物，名稱後面附上等級、名字與體力（Java: L1ItemInstance.getNumberedName）。
func (s *PetSystem) OpenPetList(sess *net.Session, player *world.PlayerInfo, npcObjID int32) {
	var ids []int32
	for _, item := range player.Inv.Items {
		if s.isStoredCollar(item) {
			ids = append(ids, item.ObjectID)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	rows, err := s.deps.PetRepo.LoadByItemObjIDs(ctx, ids)
	if err != nil {
		s.deps.Log.Error("讀取寄放的寵物失敗", zap.String("player", player.Name), zap.Error(err))
		return
	}
	if len(rows) == 0 {
		handler.SendSystemMessage(sess, "沒有可以領取的寵物。")
		return
	}
	pets := make([]handler.PetListEntry, 0, len(rows))
	for _, row := range rows {
		collar := player.Inv.FindByObjectID(row.ItemObjID)
		pets = append(pets, handler.PetListEntry{
			Collar: collar,
			Name:   fmt.Sprintf("%s [Lv.%d %s]HP%d", collar.Name, row.Level, row.Name, row.HP),
		})
	}
	handler.SendPetList(sess, npcObjID, pets)
}

// WithdrawPets 領出選取的寵物，每隻收一次費用；金幣或魅力不足就停止。
func (s *PetSystem) WithdrawPets(sess *net.Session, player *world.PlayerInfo, collarIDs []int32) {
	for _, id := range collarIDs {
		collar := player.Inv.FindByObjectID(id)
		if collar == nil || !s.isStoredCollar(collar) {
			continue
		}
		if player.Inv.GetAdena() < handler.PetWithdrawFee {
			handler.SendServerMessage(sess, 189) // 金幣不足。
			return
		}
		if !s.summonPet(sess, player, collar) {
			return
		}
		s.deps.NpcSvc.ConsumeAdena(sess, player, handler.PetWithdrawFee)
	}
}

// isStoredCollar 判斷是否為寵物項圈，而且寵物不在身邊。
func (s *PetSystem) isStoredCollar(item *world.InvItem) bool {
	return handler.IsPetCollar(item.ItemID) && s.deps.World.GetPetByItemObjID(item.ObjectID) == nil
}
