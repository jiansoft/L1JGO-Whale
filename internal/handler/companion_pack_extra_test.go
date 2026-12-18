package handler_test

import (
	"testing"

	. "github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 寵物與召喚物的封包：血量超過上限、死亡狀態、各種態勢都要能組出封包。
func TestCompanionPacketsCoverStatesAndRatios(t *testing.T) {
	deps := newServerDeps(t)
	_, sess := newPlayer(t, deps, 9101, "飼主")

	SendPetHpMeter(sess, 1, 500, 100) // 超過上限 → 100%
	SendPetHpMeter(sess, 1, 50, 0)
	SendSummonMenu(sess, &world.SummonInfo{})

	for _, st := range []world.PetStatus{world.PetStatusAggressive, world.PetStatusDefensive, world.PetStatusAlert} {
		SendPetCtrlMenu(sess, &world.PetInfo{Status: st}, true)
		SendPetCtrlMenu(sess, &world.PetInfo{Status: st}, false)
	}
	SendPetPack(sess, &world.PetInfo{Dead: true}, true, "飼主")
	SendPetPack(sess, &world.PetInfo{}, false, "飼主")
	SendPetInventory(sess, &world.PetInfo{})
	SendSelectTarget(sess, 1)
	SendPetEquipUpdate(sess, &world.PetInfo{}, 1, 1)

	if len(drain(sess)) == 0 {
		t.Fatal("應該送出封包")
	}
}
