package world

import "testing"

func TestNpcStatusChangesCombatValues(t *testing.T) {
	type values struct{ ac, mr, str, dex, hit, dmg int }
	current := func(n *NpcInfo) values {
		return values{n.CurrentAC(), n.CurrentMR(), n.CurrentSTR(), n.CurrentDEX(), n.CurrentHitBonus(), n.CurrentDmgBonus()}
	}
	for _, tt := range []struct {
		name   string
		skills []int32
		want   values
	}{
		{"沒有狀態", nil, values{-10, 80, 20, 15, 4, 6}},
		{"弱化術", []int32{47}, values{-10, 80, 20, 15, 3, 1}},
		{"疾病術", []int32{56}, values{2, 80, 20, 15, 4, 0}},
		{"魔法消除", []int32{153}, values{-10, 20, 20, 15, 4, 6}},
		{"護衛毀滅", []int32{183}, values{5, 80, 20, 15, 4, 6}},
		{"恐懼無助", []int32{188}, values{-5, 80, 20, 15, 4, 6}},
		{"驚悚死神", []int32{193}, values{-10, 80, 15, 15, 4, 6}},
		{"恐慌", []int32{217}, values{-10, 80, 19, 14, 4, 6}},
		{"多種狀態相加", []int32{47, 56, 183, 193, 217}, values{17, 80, 14, 14, 3, -5}},
		{"無關的狀態", []int32{11, 20}, values{-10, 80, 20, 15, 4, 6}},
	} {
		n := &NpcInfo{AC: -10, MR: 80, STR: 20, DEX: 15, HitBonus: 4, DmgBonus: 6}
		before := current(n)
		for _, id := range tt.skills {
			n.AddDebuff(id, 10)
		}
		if got := current(n); got != tt.want {
			t.Errorf("%s：%+v，應為 %+v", tt.name, got, tt.want)
		}
		n.ActiveDebuffs = nil
		if current(n) != before {
			t.Errorf("%s：狀態消失後應恢復原值", tt.name)
		}
	}
	weak := &NpcInfo{STR: 3}
	weak.AddDebuff(193, 10)
	weak.AddDebuff(217, 10)
	if weak.CurrentSTR() != 0 || weak.CurrentDEX() != 0 {
		t.Error("能力值不可為負")
	}
}

func TestNpcSpeedState(t *testing.T) {
	for _, tt := range []struct {
		skill  int32
		state  byte
		millis int
	}{{0, NpcSpeedNormal, 1000}, {29, NpcSpeedSlow, 2000}, {76, NpcSpeedSlow, 2000}, {152, NpcSpeedSlow, 2000}, {43, NpcSpeedHaste, 750}, {54, NpcSpeedHaste, 750}} {
		n := &NpcInfo{}
		if tt.skill != 0 {
			n.AddDebuff(tt.skill, 10)
		}
		if n.SpeedState() != tt.state || n.SpeedAdjusted(1000) != tt.millis {
			t.Errorf("技能 %d：狀態 %d、間隔 %d", tt.skill, n.SpeedState(), n.SpeedAdjusted(1000))
		}
	}
}

func TestDrainManaIsCappedPerMonster(t *testing.T) {
	n := &NpcInfo{MP: 100}
	for _, tt := range []struct{ amount, gained, left int32 }{
		{30, 30, 70}, {-5, 0, 70}, {30, 10, 40}, {30, 0, 10}, {30, 0, 0},
	} {
		if got := n.DrainMana(tt.amount); got != tt.gained || n.MP != tt.left {
			t.Errorf("吸 %d：得到 %d、剩 %d，應為 %d、%d", tt.amount, got, n.MP, tt.gained, tt.left)
		}
	}
}
