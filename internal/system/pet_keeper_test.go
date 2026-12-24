package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// store 給飼主一個收著寵物的項圈。
func (f *petFlow) store(t *testing.T, name string, level int16) *world.InvItem {
	t.Helper()
	collar := give(t, f.deps, f.owner, petCollarNormal, 1)
	err := f.deps.PetRepo.Save(t.Context(), &persist.PetRow{
		ItemObjID: collar.ObjectID, NpcID: wildDog, Name: name, Level: level, HP: 90, MaxHP: 100, MP: 5, MaxMP: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	return collar
}

// 寄放會收回身邊所有寵物；領取清單只列出收著的寵物，看得出是哪一隻；每領一隻收 115 金幣。
func TestPetKeeper(t *testing.T) {
	f := newPetFlow(t)
	sess := f.owner.Session
	give(t, f.deps, f.owner, petCollarNormal, 1) // 沒有寵物資料的項圈
	f.drain()
	f.pets.OpenPetList(sess, f.owner, 7003)
	if got := drainSkillTestPackets(sess); len(got) != 1 || got[0][0] != packet.S_OPCODE_MESSAGE {
		t.Fatalf("沒有寵物可領時應說明：%v", got)
	}

	first, second := f.store(t, "Dog", 10), f.store(t, "Wolf", 20)
	out, _ := f.adopt(t, wildDog)
	f.pets.OpenPetList(sess, f.owner, 7003)
	got := drainSkillTestPackets(sess)
	if len(got) != 1 || got[0][0] != packet.S_OPCODE_RETRIEVE_LIST || packet.NewReader(got[0]).ReadD() != 7003 || got[0][5] != 2 || got[0][7] != 12 {
		t.Fatalf("應列出收著的兩隻：%v", got)
	}
	for _, want := range []string{"[Lv.10 Dog]HP90", "[Lv.20 Wolf]HP90"} {
		if !containsText(got, want) {
			t.Errorf("清單應有 %s", want)
		}
	}

	give(t, f.deps, f.owner, world.AdenaItemID, 3*handler.PetWithdrawFee-1)
	pets := func() int { return len(f.deps.World.GetPetsByOwner(f.owner.CharID)) }
	// 同一隻選兩次、已經帶著的、不是項圈的都不收費
	f.pets.WithdrawPets(sess, f.owner, []int32{first.ObjectID, first.ObjectID, out.ItemObjID, f.owner.Inv.FindByItemID(world.AdenaItemID).ObjectID, 999999})
	if pets() != 2 || total(f.owner, world.AdenaItemID) != 2*handler.PetWithdrawFee-1 {
		t.Fatalf("應多領一隻並收一次費用：%d 隻，剩 %d", pets(), total(f.owner, world.AdenaItemID))
	}
	third := f.store(t, "Fox", 5)
	f.pets.WithdrawPets(sess, f.owner, []int32{second.ObjectID, third.ObjectID})
	if pets() != 3 || total(f.owner, world.AdenaItemID) != handler.PetWithdrawFee-1 {
		t.Fatalf("金幣不夠領第二隻：%d 隻，剩 %d", pets(), total(f.owner, world.AdenaItemID))
	}

	f.pets.DepositPets(f.owner)
	if pets() != 0 {
		t.Fatalf("寄放後不應還有寵物跟著：%d", pets())
	}
	row, err := f.deps.PetRepo.LoadByItemObjID(t.Context(), out.ItemObjID)
	if err != nil || row.Level != out.Level {
		t.Fatalf("寄放的寵物要存檔：%+v %v", row, err)
	}

	// 讀取失敗時不顯示清單
	f.drain()
	f.deps.PetRepo = persist.NewPetRepo(closedDB(t))
	f.pets.OpenPetList(sess, f.owner, 7003)
	if got := drainSkillTestPackets(sess); len(got) != 0 {
		t.Fatalf("讀取失敗不應送出清單：%v", got)
	}
}

// 點項圈叫出寵物要用掉一個召喚笛；叫不出來就不扣，收回寵物也不用笛子。
func TestPetCollarUsesFlute(t *testing.T) {
	f := newPetFlow(t)
	sess := f.owner.Session
	collar := f.store(t, "Dog", 10)
	use := func() (refused bool) {
		f.drain()
		f.pets.UsePetCollar(sess, f.owner, collar)
		return hasServerMessage(drainSkillTestPackets(sess), 79)
	}
	out := func() bool { return f.deps.World.GetPetByItemObjID(collar.ObjectID) != nil }

	if !use() || out() {
		t.Fatal("沒有笛子應提示沒有任何事情發生")
	}
	give(t, f.deps, f.owner, petFlute, 2)
	f.owner.Cha = 0
	if use(); out() || total(f.owner, petFlute) != 2 {
		t.Fatal("魅力不足叫不出寵物，也不可扣笛子")
	}
	f.owner.Cha = 60
	if use(); !out() || total(f.owner, petFlute) != 1 {
		t.Fatalf("應叫出寵物並用掉一個笛子，剩 %d", total(f.owner, petFlute))
	}
	if use(); out() || total(f.owner, petFlute) != 1 {
		t.Fatal("收回寵物不用笛子")
	}
}

// 帶寵物需要的魅力含職業加成：騎士沒有、精靈 +12、其他 +6，和馴服時相同。
func TestPetCharismaByClass(t *testing.T) {
	f := newPetFlow(t)
	collars := make([]*world.InvItem, 0, 4)
	for range 4 {
		collars = append(collars, f.store(t, "Dog", 10))
	}
	for _, tt := range []struct {
		name  string
		class int16
		want  int
	}{{"王族", 0, 2}, {"騎士", 1, 1}, {"精靈", 2, 3}, {"法師", 3, 2}} {
		f.owner.Cha, f.owner.ClassType = 11, tt.class
		for _, collar := range collars {
			f.useCollar(t, collar)
		}
		if got := len(f.deps.World.GetPetsByOwner(f.owner.CharID)); got != tt.want {
			t.Errorf("%s：魅力 11 應能帶 %d 隻，實得 %d", tt.name, tt.want, got)
		}
		f.pets.DepositPets(f.owner)
		f.drain()
	}
}
