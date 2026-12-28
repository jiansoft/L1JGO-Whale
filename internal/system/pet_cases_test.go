package system

// 寵物：資料庫出問題、背包太重、帶著裝備進化時，都不能弄丟主人的寵物與道具。

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// 太重時馴服仍然拿得到項圈：怪已經收走了，不給項圈等於憑空消失。
func TestTamingWhileOverweightStillGivesTheCollar(t *testing.T) {
	f := newPetFlow(t)
	heavy := give(t, f.deps, f.owner, tooth, 1)
	heavy.Weight = 1 << 30
	npc := f.npc(t, wildDog, f.owner.X+1, f.owner.Y)
	npc.HP = npc.MaxHP / 4
	f.pets.TameNpc(f.owner.Session, f.owner, npc)
	pets := f.deps.World.GetPetsByOwner(f.owner.CharID)
	if len(pets) != 1 || f.owner.Inv.FindByObjectID(pets[0].ItemObjID) == nil {
		t.Fatalf("應該拿到項圈與寵物 %v", pets)
	}
}

func TestPetCollarNeedsTheDatabase(t *testing.T) {
	f := newPetFlow(t)
	collar := give(t, f.deps, f.owner, petCollarNormal, 1)
	f.deps.PetRepo = nil
	f.useCollar(t, collar)
	if len(f.deps.World.GetPetsByOwner(f.owner.CharID)) != 0 {
		t.Fatal("讀不到寵物資料就叫不出來")
	}
	// 名字查不到有沒有人用，當成有人用
	f.deps.PetRepo = persist.NewPetRepo(closedDB(t))
	if !f.pets.petNameTaken("小白") {
		t.Fatal("查詢失敗時不可放行")
	}
}

// 進化：身上的裝備先脫下（能力值跟著退回），沒取過名字的換成新種類的名字；血量再少也留 1 點。
func TestEvolvingPetTakesOffGearAndRenames(t *testing.T) {
	f := newPetFlow(t)
	pet, _ := f.adopt(t, wildDog)
	kind := f.deps.PetTypes.Get(wildDog)
	pet.Name, pet.MaxHP = kind.Name, 1
	weapon := &world.PetInvItem{ItemID: tooth, ObjectID: 9001, IsWeapon: true}
	pet.Items = []*world.PetInvItem{weapon}
	f.pets.equipPetWeapon(pet, weapon)
	stone := give(t, f.deps, f.owner, kind.EvolvItemID, 1)

	// 進化後的種類不存在時什麼都不動
	npcs := f.deps.Npcs
	f.deps.Npcs = &data.NpcTable{}
	f.pets.GiveToPet(f.owner.Session, f.owner, pet, stone, 1)
	f.deps.Npcs = npcs
	if pet.NpcID != wildDog || total(f.owner, kind.EvolvItemID) != 1 {
		t.Fatal("種類不存在不可進化")
	}

	f.pets.GiveToPet(f.owner.Session, f.owner, pet, stone, 1)
	if pet.WeaponObjID != 0 || weapon.Equipped || pet.DamageByWeapon != 0 {
		t.Error("進化時裝備要脫下")
	}
	if pet.Name != npcs.Get(kind.EvolvNpcID).Name || pet.MaxHP != 1 {
		t.Errorf("名字 %q 血量上限 %d", pet.Name, pet.MaxHP)
	}
}

// 不是食物也不是藥水的東西，寵物照樣吃掉。
func TestPetEatsAnythingElse(t *testing.T) {
	f := newPetFlow(t)
	pet, _ := f.adopt(t, wildDog)
	f.give(t, pet, 40088) // 變身卷軸
	if total(f.owner, 40088) != 0 {
		t.Fatal("應該被吃掉")
	}
}

func TestBuyingPet(t *testing.T) {
	f := newPetFlow(t)
	sess := f.owner.Session
	buyPet(f.deps, sess, f.owner, 999999999, 5)
	if total(f.owner, petCollarNormal) != 0 {
		t.Fatal("沒有這種寵物不給項圈")
	}
	heavy := give(t, f.deps, f.owner, tooth, 1)
	heavy.Weight = 1 << 30
	buyPet(f.deps, sess, f.owner, wildDog, 5)
	if total(f.owner, petCollarNormal) != 0 {
		t.Fatal("太重買不了")
	}
	f.owner.Inv.RemoveItem(heavy.ObjectID, 1)

	f.drain()
	buyPet(f.deps, sess, f.owner, wildDog, 5)
	collar := f.owner.Inv.FindByItemID(petCollarNormal)
	row, err := f.deps.PetRepo.LoadByItemObjID(t.Context(), collar.ObjectID)
	if err != nil || row == nil || row.NpcID != wildDog || row.Level != 5 || row.MaxHP <= 0 || row.HP != row.MaxHP {
		t.Fatalf("買來的寵物要存進資料庫 %+v %v", row, err)
	}
	// 存檔失敗只記錄，不會當掉
	f.deps.PetRepo = persist.NewPetRepo(closedDB(t))
	f.drain()
	buyPet(f.deps, sess, f.owner, wildDog, 5)
	if total(f.owner, petCollarNormal) != 2 {
		t.Fatal("第二個項圈")
	}
}
