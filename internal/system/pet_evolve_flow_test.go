package system

// 寵物進化與裝備穿脫：道具各消耗一次，裝備不因進化而消失。

import (
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/world"
)

func TestPetEvolutionAndEquipment(t *testing.T) {
	f := newPetFlow(t)
	const evolveItem = 40070
	var npcID, equipID int32
	for id := int32(45000); id < 47000; id++ {
		pt := f.deps.PetTypes.Get(id)
		if pt == nil || f.deps.Npcs.Get(id) == nil {
			continue
		}
		if npcID == 0 && pt.CanEvolve() && pt.EvolvItemID == evolveItem && f.deps.Npcs.Get(pt.EvolvNpcID) != nil {
			npcID = id
		}
		if equipID == 0 && pt.CanEquip && !petNoEquipNpcIDs[id] {
			equipID = id
		}
	}
	if npcID == 0 || equipID == 0 {
		t.Fatalf("可進化=%d 可裝備=%d", npcID, equipID)
	}
	pet, _ := f.adopt(t, equipID)

	var gear []int32
	for id := int32(40000); id < 42000 && len(gear) < 40; id++ {
		if f.deps.PetItems.Get(id) != nil && f.deps.Items.Get(id) != nil {
			gear = append(gear, id)
		}
	}
	if len(gear) < 2 {
		t.Fatalf("寵物裝備只有 %d 種", len(gear))
	}
	baseAC := pet.AC
	for _, id := range gear {
		f.give(t, pet, id)
	}
	for listNo := range pet.Items {
		f.pets.UsePetItem(f.owner.Session, pet, listNo) // 穿上（同部位會替換）
		f.pets.UsePetItem(f.owner.Session, pet, listNo) // 脫下
		f.drain()
	}
	if pet.AC != baseAC || pet.WeaponObjID != 0 || pet.ArmorObjID != 0 {
		t.Fatalf("全部脫下後應回到原值：AC %d → %d", baseAC, pet.AC)
	}
	for listNo := range pet.Items {
		f.pets.UsePetItem(f.owner.Session, pet, listNo)
	}
	f.pets.UsePetItem(f.owner.Session, pet, -1)
	f.pets.UsePetItem(f.owner.Session, pet, len(pet.Items))
	carried := len(pet.Items)
	f.pets.UsePetCollar(f.owner.Session, f.owner, f.owner.Inv.FindByObjectID(pet.ItemObjID))
	if f.deps.World.GetPetByItemObjID(pet.ItemObjID) != nil || total(f.owner, gear[0]) != 1 {
		t.Fatal("收回寵物後裝備應回到主人")
	}
	f.owner.Inv = world.NewInventory()
	pet, collar := f.adopt(t, npcID)
	carried = len(pet.Items)

	// 等級不足或道具不對時不進化、不消耗
	pet.Level = 29
	f.give(t, pet, evolveItem)
	pet.Level = 30
	other := give(t, f.deps, f.owner, 40010, 1)
	f.pets.GiveToPet(f.owner.Session, f.owner, pet, other, 1)
	if pet.NpcID != npcID || total(f.owner, 40010) != 1 {
		t.Fatal("不應進化")
	}

	stone := f.owner.Inv.FindByItemID(evolveItem)
	if stone == nil {
		stone = give(t, f.deps, f.owner, evolveItem, 1)
	}
	stones := total(f.owner, evolveItem)
	maxHP := pet.MaxHP
	f.pets.GiveToPet(f.owner.Session, f.owner, pet, stone, 1)
	f.drain()
	want := f.deps.PetTypes.Get(npcID).EvolvNpcID
	if pet.NpcID != want || pet.Level != 1 || pet.MaxHP != max(maxHP/2, 1) {
		t.Fatalf("進化結果：npc=%d level=%d hp=%d", pet.NpcID, pet.Level, pet.MaxHP)
	}
	if total(f.owner, evolveItem) != stones-1 {
		t.Fatalf("進化道具應消耗一個：%d → %d", stones, total(f.owner, evolveItem))
	}
	if f.owner.Inv.FindByObjectID(collar.ObjectID) != nil || total(f.owner, petCollarHigher) != 1 {
		t.Fatal("舊項圈應換成高等項圈")
	}
	if slices.ContainsFunc(pet.Items, func(it *world.PetInvItem) bool { return it.Equipped }) || len(pet.Items) != carried {
		t.Fatalf("進化後裝備應脫下且不遺失：%d → %d", carried, len(pet.Items))
	}
	saved, err := f.deps.PetRepo.LoadByItemObjID(t.Context(), pet.ItemObjID)
	if err != nil || saved == nil || saved.NpcID != want {
		t.Fatalf("新項圈的寵物資料未寫入：%v %v", saved, err)
	}
}
