package world

import "testing"

// 收回寵物時身上道具原樣回到主人背包，寵物欄清空。
func TestReturnPetItemsGivesEverythingBack(t *testing.T) {
	s := NewState()
	owner := &PlayerInfo{CharID: 1, Inv: NewInventory()}
	pet := &PetInfo{ID: 2, OwnerCharID: 1, WeaponObjID: 10, ArmorObjID: 11,
		Items: []*PetInvItem{{ItemID: 40, ObjectID: 10, Name: "牙"}, {ItemID: 41, ObjectID: 11, Name: "甲"}}}
	got := s.ReturnPetItems(owner, pet)
	if len(got) != 2 || len(owner.Inv.Items) != 2 || pet.Items != nil || pet.WeaponObjID != 0 || pet.ArmorObjID != 0 || !owner.Dirty {
		t.Fatalf("歸還結果：%d 件，背包 %d 件，寵物=%+v", len(got), len(owner.Inv.Items), pet)
	}
	if s.ReturnPetItems(owner, pet) != nil {
		t.Fatal("沒有道具時不應回傳任何東西")
	}
}
