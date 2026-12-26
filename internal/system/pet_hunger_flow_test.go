package system

import (
	"context"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 餓到 0 的寵物停下來不聽命令，餵了才會好；飽食度會存檔。
func TestHungryPetRefusesOrders(t *testing.T) {
	const apple = 40064 // 營養度 50，一個加 5
	f := newPetFlow(t)
	ws := f.deps.World
	pet, collar := f.adopt(t, wildDog)
	sess := f.owner.Session
	defy := f.deps.PetTypes.Get(wildDog).DefyMsgID
	if defy == 0 || pet.Food != world.PetFoodNew {
		t.Fatalf("拒絕訊息 %d、飽食度 %d", defy, pet.Food)
	}
	ai := NewCompanionAISystem(ws, f.deps)

	f.pets.HandlePetAction(sess, f.owner, pet, "aggressive")
	pet.Food, pet.FoodTimer = 2, 1
	f.drain()
	ai.tickPets()
	if pet.Food != 0 || pet.Status != world.PetStatusRest || !hasNpcChatPacket(drainSkillTestPackets(sess), pet.ID, 0) {
		t.Fatalf("餓到 0 應停下來並提醒主人：飽食度 %d 狀態 %d", pet.Food, pet.Status)
	}
	f.pets.HandlePetAction(sess, f.owner, pet, "aggressive")
	if pet.Status != world.PetStatusRest || !hasNpcChatPacket(drainSkillTestPackets(sess), pet.ID, 0) {
		t.Error("太餓時不聽命令")
	}
	run := scriptRun{s: f.deps.NpcScript.(*NpcScriptSystem), sess: sess, player: f.owner}
	run.callPets()
	if pet.Status != world.PetStatusRest || !hasNpcChatPacket(drainSkillTestPackets(sess), pet.ID, 0) {
		t.Error("太餓時叫不動")
	}

	apples := give(t, f.deps, f.owner, apple, 30)
	f.pets.GiveToPet(sess, f.owner, pet, apples, 4)
	if pet.Food != 20 || total(f.owner, apple) != 26 {
		t.Fatalf("吃 4 個：飽食度 %d 剩 %d", pet.Food, total(f.owner, apple))
	}
	f.pets.HandlePetAction(sess, f.owner, pet, "defensive")
	run.callPets()
	if pet.Status != world.PetStatusWhistle || !hasNpcChatPacket(drainSkillTestPackets(sess), pet.ID, 0) {
		t.Error("吃過東西就會聽話，並且回應主人")
	}
	f.pets.GiveToPet(sess, f.owner, pet, apples, 26)
	if pet.Food != world.PetFoodFull || total(f.owner, apple) != 10 {
		t.Fatalf("只吃到飽：飽食度 %d 剩 %d", pet.Food, total(f.owner, apple))
	}
	f.pets.GiveToPet(sess, f.owner, pet, apples, 1)
	if total(f.owner, apple) != 10 {
		t.Error("很飽時不吃")
	}

	pet.Food = 77
	f.pets.CollectPet(pet, f.owner)
	row, err := f.deps.PetRepo.LoadByItemObjID(context.Background(), collar.ObjectID)
	if err != nil || row.Food != 77 {
		t.Fatalf("飽食度應存檔：%+v %v", row, err)
	}
	f.useCollar(t, collar)
	if again := ws.GetPetByItemObjID(collar.ObjectID); again == nil || again.Food != 77 || again.FoodTimer == 0 {
		t.Fatalf("領出來後應沿用飽食度並開始計時：%+v", again)
	}
}

// 馴服：保留當時的血魔，每隻占 6 點魅力；老虎、浣熊、高麗幼犬復活過就不能再馴服（l1j-tw C_GiveItem.tamePet）。
func TestTamingKeepsWounds(t *testing.T) {
	const raccoon, puppy = 45044, 45711
	f := newPetFlow(t)
	ws := f.deps.World
	tame := func(npcID, hp int32, revived bool, cha int16) *world.PetInfo {
		t.Helper()
		for _, old := range ws.GetPetsByOwner(f.owner.CharID) {
			ws.RemovePet(old.ID)
		}
		f.owner.Cha = cha
		npc := f.npc(t, npcID, f.owner.X+1, f.owner.Y)
		npc.HP, npc.MaxHP, npc.MP, npc.MaxMP, npc.Resurrected = hp, 90, 3, 20, revived
		f.pets.TameNpc(f.owner.Session, f.owner, npc)
		f.drain()
		pets := ws.GetPetsByOwner(f.owner.CharID)
		if len(pets) == 0 {
			ws.RemoveNpc(npc.ID)
			return nil
		}
		return pets[0]
	}

	pet := tame(wildDog, 20, true, 60)
	if pet == nil || pet.HP != 20 || pet.MaxHP != 90 || pet.MP != 3 || pet.MaxMP != 20 || pet.Food != world.PetFoodNew || pet.FoodTimer == 0 {
		t.Fatalf("馴服後應保留血魔：%+v", pet)
	}
	if row, err := f.deps.PetRepo.LoadByItemObjID(context.Background(), pet.ItemObjID); err != nil || row.HP != 20 || row.Food != world.PetFoodNew {
		t.Errorf("存檔 %+v %v", row, err)
	}
	if tame(wildDog, 30, false, 60) != nil {
		t.Error("血量剛好三分之一還不能馴服")
	}
	for _, id := range []int32{raccoon, puppy} {
		if tame(id, 10, true, 60) != nil {
			t.Errorf("%d 復活過就不能馴服", id)
		}
	}
	f.owner.ClassType = 1 // 騎士沒有加成
	if tame(puppy, 10, false, 6) == nil {
		t.Error("高麗幼犬也只要 6 點魅力")
	}
	if tame(puppy, 10, false, 5) != nil {
		t.Error("魅力不夠不能馴服")
	}
}

// 復活過的怪物要記下來，重新出生之後就不算。
func TestResurrectedMonsterIsMarked(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	npc := w.npc(t, wildDog, p.X+1, p.Y)
	npc.Dead = true
	if !w.deps.Skill.(*SkillSystem).resurrectNpcWithHP(npc, 10) || !npc.Resurrected {
		t.Fatal("復活後應留下記號")
	}
}

// 命令一次下給主人全部的寵物與召喚獸；解散只解散點到的那一隻（l1j-tw onFinalAction）。
func TestOrdersReachEveryCompanion(t *testing.T) {
	f := newPetFlow(t)
	ws := f.deps.World
	first, _ := f.adopt(t, wildDog)
	second, _ := f.adopt(t, wildDog)
	strong, _ := f.adopt(t, wildDog)
	strong.Level = f.owner.Level + 1
	sum := &world.SummonInfo{ID: world.NextNpcID(), OwnerCharID: f.owner.CharID, NameID: "$1", HP: 10, MaxHP: 10,
		Status: world.SummonRest, X: f.owner.X, Y: f.owner.Y + 1, MapID: f.owner.MapID}
	ws.AddSummon(sum)
	order := func(id int32, action string) {
		handler.HandleNpcAction(f.owner.Session, reqBytes(id, action), f.deps)
	}

	order(first.ID, "aggressive")
	if first.Status != world.PetStatusAggressive || second.Status != world.PetStatusAggressive || sum.Status != world.SummonAggressive {
		t.Errorf("命令寵物：%d %d %d", first.Status, second.Status, sum.Status)
	}
	if strong.Status != world.PetStatusRest {
		t.Error("等級比主人高的寵物不聽話")
	}
	order(sum.ID, "alert")
	if first.Status != world.PetStatusAlert || sum.Status != world.SummonAlert || sum.HomeX != sum.X || first.HomeX != first.X {
		t.Errorf("命令召喚獸：%d %d", first.Status, sum.Status)
	}
	for action, status := range map[string]world.SummonStatus{"defensive": world.SummonDefensive, "extend": world.SummonExtend, "stay": world.SummonRest} {
		sum.AggroTarget = 5
		if order(sum.ID, action); sum.Status != status || sum.AggroTarget != 0 {
			t.Errorf("%s 之後召喚獸狀態 %d 目標 %d", action, sum.Status, sum.AggroTarget)
		}
	}

	for _, id := range []int32{first.ID, second.ID, strong.ID} {
		order(id, "dismiss")
		if ws.GetPet(id) != nil || ws.GetSummon(sum.ID) == nil {
			t.Fatal("只解散點到的那一隻")
		}
	}
	f.drain()
	order(sum.ID, "dismiss")
	if ws.GetSummon(sum.ID) != nil && !sum.Dead {
		t.Error("召喚獸應解散")
	}
}
