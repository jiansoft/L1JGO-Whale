package skillcalc

import "testing"

func TestResurrectEffect(t *testing.T) {
	if r := ResurrectEffect(61); r == nil || r.HPRatio != 0.5 || r.MPRatio != 0 {
		t.Errorf("返生術 %+v", r)
	}
	if r := ResurrectEffect(75); r == nil || r.HPRatio != 1 || r.MPRatio != 1 {
		t.Errorf("終極返生術 %+v", r)
	}
	if ResurrectEffect(18) != nil {
		t.Error("技能 18 是對不死族即死，不是復活技能")
	}
	r := ResurrectEffect(61)
	r.HPRatio = 9
	if ResurrectEffect(61).HPRatio != 0.5 {
		t.Error("回傳值要是獨立副本")
	}
}

func TestSpellTiers(t *testing.T) {
	if SpellTiers(7) != nil || SpellTiers(-1) != nil {
		t.Error("未知職業回傳 nil")
	}
	wiz := SpellTiers(3)
	if len(wiz) != 3 || wiz[2] != (SpellTier{3, 3, 12, 900}) {
		t.Fatalf("法師 %+v", wiz)
	}
	wiz[0].Cost = 1
	if SpellTiers(3)[0].Cost != 100 {
		t.Error("回傳值要是獨立副本")
	}
	// 每個職業的分段：等級範圍連續遞增、角色等級與價格遞增
	for class := range 7 {
		tiers := SpellTiers(class)
		if len(tiers) == 0 {
			t.Fatalf("職業 %d 沒有分段", class)
		}
		for i := 1; i < len(tiers); i++ {
			if tiers[i].MinSkillLevel != tiers[i-1].MaxSkillLevel+1 || tiers[i].MinCharLevel <= tiers[i-1].MinCharLevel || tiers[i].Cost <= tiers[i-1].Cost {
				t.Errorf("職業 %d 第 %d 段不是遞增：%+v", class, i, tiers)
			}
		}
	}
}
