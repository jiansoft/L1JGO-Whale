package world

import "testing"

// 走路與攻擊讓回復變慢，取較慢的一種。
func TestRegenPace(t *testing.T) {
	p := &PlayerInfo{}
	for _, tt := range []struct {
		name string
		do   func()
		want int
	}{
		{"沒有動作", func() {}, RegenIdle},
		{"走路", func() { p.SlowRegen(RegenMoving) }, RegenMoving},
		{"走路又攻擊", func() { p.SlowRegen(RegenAttacking); p.SlowRegen(RegenMoving) }, RegenAttacking},
	} {
		if tt.do(); p.RegenPoints() != tt.want {
			t.Errorf("%s：應為 %d", tt.name, tt.want)
		}
	}
}

func TestCompanionSpeedState(t *testing.T) {
	hasted := map[int32]int{StatusHastePotion: 5}
	if (&PetInfo{}).SpeedState() != NpcSpeedNormal || (&SummonInfo{}).SpeedState() != NpcSpeedNormal {
		t.Error("平常是普通速度")
	}
	if (&PetInfo{Statuses: hasted}).SpeedState() != NpcSpeedHaste || (&SummonInfo{Statuses: hasted}).SpeedState() != NpcSpeedHaste {
		t.Error("喝了加速藥水要加速")
	}
}
