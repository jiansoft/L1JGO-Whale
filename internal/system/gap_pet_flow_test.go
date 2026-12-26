package system

// 寵物的邊界：資料缺漏的項圈、不合法的裝備操作與進化條件。

import (
	"context"
	"testing"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// 資料庫只有項圈、沒有血量魔力時，以種類模板補上，並且一律滿血召喚。
func TestPetCollarFallsBackToTemplateVitals(t *testing.T) {
	f := newPetFlow(t)
	for _, c := range []struct {
		name         string
		hp, mp       int32
		maxHP, maxMP int32
	}{
		{"全部為零", 0, 0, 0, 0},
		{"只有現值", 20, 8, 0, 0},
		{"只有上限", 0, 0, 90, 40},
	} {
		collar := give(t, f.deps, f.owner, petCollarNormal, 1)
		row := &persist.PetRow{ItemObjID: collar.ObjectID, NpcID: wildDog, Name: "寵物", Level: 5, HP: c.hp, MP: c.mp, MaxHP: c.maxHP, MaxMP: c.maxMP}
		if err := f.deps.PetRepo.Save(context.Background(), row); err != nil {
			t.Fatal(err)
		}
		f.useCollar(t, collar)
		f.drain()
		pet := f.deps.World.GetPetByItemObjID(collar.ObjectID)
		if pet == nil || pet.MaxHP <= 0 || pet.HP != pet.MaxHP || pet.MaxMP < 0 {
			t.Fatalf("%s：%+v", c.name, pet)
		}
		f.pets.UsePetCollar(f.owner.Session, f.owner, collar) // 收回
		f.drain()
	}
	// 項圈沒有對應的寵物資料，或寵物種類已不存在
	orphan := give(t, f.deps, f.owner, petCollarNormal, 1)
	f.useCollar(t, orphan)
	ghost := give(t, f.deps, f.owner, petCollarNormal, 1)
	_ = f.deps.PetRepo.Save(context.Background(), &persist.PetRow{ItemObjID: ghost.ObjectID, NpcID: 999999999, Name: "鬼", Level: 1, HP: 1, MaxHP: 1})
	f.useCollar(t, ghost)
	if f.deps.World.GetPetByItemObjID(orphan.ObjectID) != nil || f.deps.World.GetPetByItemObjID(ghost.ObjectID) != nil {
		t.Fatal("沒有資料的項圈不應召喚寵物")
	}
}

// 裝備與卸下：資料表缺漏、物品未知、卸下時裝備已不在清單內，都不應破壞寵物能力值。
func TestPetEquipmentGuards(t *testing.T) {
	f := newPetFlow(t)
	pet, _ := f.adopt(t, wildDog)
	pets := f.pets
	saved := f.deps.PetItems

	weapon := &world.PetInvItem{ItemID: tooth, ObjectID: 9001, IsWeapon: true}
	armor := &world.PetInvItem{ItemID: 40750, ObjectID: 9002}
	unknown := &world.PetInvItem{ItemID: 999999999, ObjectID: 9003, IsWeapon: true}
	pet.Items = []*world.PetInvItem{weapon, armor, unknown}

	f.deps.PetItems = nil
	pets.equipPetWeapon(pet, weapon)
	pets.equipPetArmor(pet, armor)
	f.deps.PetItems = saved
	pets.equipPetWeapon(pet, unknown)
	pets.equipPetArmor(pet, unknown)
	if pet.WeaponObjID != 0 || pet.ArmorObjID != 0 || weapon.Equipped {
		t.Fatal("資料缺漏時不可裝備")
	}

	// 裝備後把物品從清單拿掉，再卸下也不會出錯
	pets.equipPetWeapon(pet, weapon)
	pets.equipPetArmor(pet, armor)
	pet.Items = nil
	pets.unequipPetWeapon(pet)
	pets.unequipPetArmor(pet)
	pets.unequipPetWeapon(pet) // 已卸下
	pets.unequipPetArmor(pet)
	if pet.WeaponObjID != 0 || pet.ArmorObjID != 0 {
		t.Fatal("卸下後欄位應清空")
	}

	// 沒有資料表時卸下：不扣能力值
	pet.Items = []*world.PetInvItem{weapon, armor}
	weapon.Equipped, armor.Equipped = true, true
	pet.WeaponObjID, pet.ArmorObjID = weapon.ObjectID, armor.ObjectID
	f.deps.PetItems = nil
	pets.unequipPetWeapon(pet)
	pets.unequipPetArmor(pet)
	f.deps.PetItems = saved

	// UsePetItem 的各個出口
	pet.Items = []*world.PetInvItem{weapon, armor}
	for _, listNo := range []int{-1, 5, 0, 0, 1, 1} {
		pets.UsePetItem(f.owner.Session, pet, listNo)
	}
	pet.NpcID = 45034
	for id := range petNoEquipNpcIDs {
		pet.NpcID = id
		break
	}
	pets.UsePetItem(f.owner.Session, pet, 0)
	f.drain()
}

// 勝利果實不看等級；進化用的果實可以疊在一起，一次只用掉一個。
func TestPetEvolutionWithVictoryFruit(t *testing.T) {
	f := newPetFlow(t)
	var npcID int32
	for id := int32(45000); id < 100000 && npcID == 0; id++ {
		if pt := f.deps.PetTypes.Get(id); pt != nil && pt.EvolvItemID == victoryFruit && f.deps.Npcs.Get(id) != nil && f.deps.Npcs.Get(pt.EvolvNpcID) != nil {
			npcID = id
		}
	}
	if npcID == 0 {
		t.Fatal("沒有用勝利果實進化的寵物")
	}
	pet, _ := f.adopt(t, npcID)
	pet.Level = 5
	fruit := give(t, f.deps, f.owner, victoryFruit, 3)
	drainSkillTestPackets(f.owner.Session)
	f.pets.GiveToPet(f.owner.Session, f.owner, pet, fruit, 1)
	if pet.NpcID != f.deps.PetTypes.Get(npcID).EvolvNpcID || pet.Level != 1 {
		t.Fatalf("應進化：npc=%d level=%d", pet.NpcID, pet.Level)
	}
	if fruit.Count != 2 || f.owner.Inv.FindByObjectID(fruit.ObjectID) == nil {
		t.Fatalf("只用掉一個，剩 %d", fruit.Count)
	}
	for _, p := range drainSkillTestPackets(f.owner.Session) {
		if r := packet.NewReader(p); p[0] == packet.S_OPCODE_REMOVE_INVENTORY && r.ReadD() == fruit.ObjectID {
			t.Fatal("還有剩時不可從畫面上移除整疊")
		}
	}
}

// 進化條件不足時什麼都不改。
func TestPetEvolutionRefusals(t *testing.T) {
	f := newPetFlow(t)
	pet, collar := f.adopt(t, wildDog)
	evolved := f.deps.PetTypes.Get(wildDog)
	stone := give(t, f.deps, f.owner, evolved.EvolvItemID, 1)

	pet.Level = 29
	f.pets.evolvePet(f.owner.Session, f.owner, pet, stone)
	pet.Level = 30
	pet.NpcID = 999999999 // 沒有對應的寵物種類
	f.pets.evolvePet(f.owner.Session, f.owner, pet, stone)
	pet.NpcID = wildDog
	for id := int32(40000); id < 50000; id++ {
		if pt := f.deps.PetTypes.Get(id); pt != nil && !pt.CanEvolve() {
			pet.NpcID = id
			break
		}
	}
	f.pets.evolvePet(f.owner.Session, f.owner, pet, stone)
	if total(f.owner, evolved.EvolvItemID) != 1 || f.owner.Inv.FindByObjectID(collar.ObjectID) == nil {
		t.Fatal("條件不符不應消耗進化道具或項圈")
	}
}
