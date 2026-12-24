package world

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
)

var companionTemplate = &data.NpcTemplate{
	NpcID: 45034, GfxID: 1, NameID: "$1", Name: "狗", Level: 5, HP: 60, MP: 20, AC: 6, STR: 12, DEX: 9, MR: 3,
	AtkSpeed: 960, PassiveSpeed: 640, Ranged: 1, DamageReduction: 2, HPR: 5, HPRInterval: 400, MPR: 3, MPRInterval: 200,
}

// 套用模板只換種類的數值，寵物自己的名字、等級、血魔與裝備加成不變。
func TestPetUseTemplate(t *testing.T) {
	pet := &PetInfo{Name: "小黑", Level: 30, HP: 50, MaxHP: 200, MP: 1, MaxMP: 10, AddStr: 2, MoveSpeed: 1}
	pet.UseTemplate(companionTemplate, nil)
	if pet.NpcID != 45034 || pet.AC != 6 || pet.STR != 12 || pet.BaseLevel != 5 || pet.DamageReduction != 2 || pet.AtkSpeed != 960 || pet.MoveSpeed != 0 {
		t.Errorf("種類數值 %+v", pet)
	}
	if pet.Name != "小黑" || pet.Level != 30 || pet.HP != 50 || pet.MaxHP != 200 || pet.AddStr != 2 {
		t.Errorf("寵物自己的數值被改掉 %+v", pet)
	}

	for i, want := range []bool{false, true, false, true} {
		if got := pet.TickRegen(); got != want {
			t.Errorf("第 %d 次回血=%v", i+1, got)
		}
	}
	if pet.HP != 60 || pet.MP != 10 {
		t.Errorf("回復後 HP=%d MP=%d", pet.HP, pet.MP)
	}
	pet.Dead = true
	if pet.TickRegen() || pet.TickRegen() || pet.HP != 60 {
		t.Error("死亡的寵物不應回血")
	}
}

func TestSummonUseTemplate(t *testing.T) {
	sum := &SummonInfo{OwnerCharID: 7, Tamed: true}
	tmpl := *companionTemplate
	tmpl.UndeadType = data.UndeadNormal
	sum.UseTemplate(&tmpl, nil)
	if sum.Name != "狗" || sum.Level != 5 || sum.HP != 60 || sum.MaxHP != 60 || sum.MP != 20 || sum.AtkDmg != 9 || sum.MoveSpd != 640 || !sum.StrongerAtNight || sum.OwnerCharID != 7 || !sum.Tamed {
		t.Errorf("召喚獸數值 %+v", sum)
	}
	sum.HP = 57
	if sum.TickRegen() || !sum.TickRegen() || sum.HP != 60 {
		t.Errorf("回血後 HP=%d，應補到上限 60", sum.HP)
	}
	sum.HP = 0
	if sum.TickRegen() || sum.TickRegen() || sum.HP != 0 {
		t.Error("沒有血量的召喚獸不應回血")
	}

	ws := NewState()
	sum.ID, sum.X, sum.Y = 9, 5, 5
	ws.AddSummon(sum)
	if ws.SummonDied(sum); ws.OccupantAt(5, 5, sum.MapID) != 0 || ws.GetSummon(9) == nil {
		t.Error("死亡的召喚獸應讓出格子但留在世界裡")
	}
}
