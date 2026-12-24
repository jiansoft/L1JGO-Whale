package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

func TestCalcMagicBonusLikeJava(t *testing.T) {
	cases := []struct {
		intel int
		want  int
	}{
		{5, -2},
		{8, -1},
		{11, 0},
		{14, 1},
		{17, 2},
		{18, 3},
		{24, 9},
		{25, 10},
		{35, 10},
		{36, 11},
		{42, 11},
		{43, 12},
		{49, 12},
		{50, 13},
		{60, 13},
	}

	for _, tc := range cases {
		if got := calcMagicBonusLikeJava(tc.intel); got != tc.want {
			t.Fatalf("INT %d magic bonus 應為 %d，實際 %d", tc.intel, tc.want, got)
		}
	}
}

func TestPlayerSpellPowerIncludesMagicLevelMagicBonusAndExtraSPLikeJava(t *testing.T) {
	player := &world.PlayerInfo{
		ClassType: 3, // 法師
		Level:     40,
		Intel:     18,
		SP:        2, // Go 欄位對應 Java _other_sp：裝備/buff 額外魔攻
	}

	if got, want := calcPlayerTrueSPLikeJava(player), 13; got != want {
		t.Fatalf("true SP 應為 magicLevel(10)+magicBonus(3)=%d，實際 %d", want, got)
	}
	if got, want := calcPlayerSPLikeJava(player), 15; got != want {
		t.Fatalf("Java getSp() 應為 trueSP+extraSP=%d，實際 %d", want, got)
	}
}

func TestPlayerBaseStatsSubtractEquipmentAndBuffsLikeJava(t *testing.T) {
	player := &world.PlayerInfo{
		Str:   30,
		Dex:   31,
		Intel: 32,
		EquipBonuses: world.EquipStats{
			AddStr: 2,
			AddDex: 3,
			AddInt: 4,
		},
		ActiveBuffs: map[int32]*world.ActiveBuff{
			42: {
				DeltaStr:   5,
				DeltaDex:   6,
				DeltaIntel: 7,
			},
		},
	}

	if got, want := calcPlayerBaseIntLikeJava(player), 21; got != want {
		t.Fatalf("Base INT 應扣掉裝備與 buff INT delta，got=%d want=%d", got, want)
	}
}
