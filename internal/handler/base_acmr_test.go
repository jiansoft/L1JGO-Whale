package handler

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 基礎 AC 由等級與基礎敏捷、基礎抗魔由職業、精神與等級／2 決定（Java resetBaseAc／resetBaseMr）。
func TestSyncBaseACMRLikeJava(t *testing.T) {
	p := &world.PlayerInfo{ClassType: 2, Level: 40, Dex: 18, Wis: 18, AC: 10}
	if !SyncBaseACMR(p) || p.AC != 0 || p.BaseMR != 25+10+20 || TotalMR(p) != 55 {
		t.Fatalf("妖精 40 級 AC=%d MR=%d", p.AC, p.BaseMR)
	}
	if SyncBaseACMR(p) {
		t.Fatal("沒有變動時回傳 false")
	}
	// 裝備加的敏捷不算基礎敏捷；裝備加的精神會算進抗魔
	p.Dex, p.Wis = 19, 19
	p.EquipBonuses.AddDex, p.EquipBonuses.AddWis = 1, 1
	if !SyncBaseACMR(p) || p.AC != 0 || p.BaseMR != 25+15+20 {
		t.Fatalf("裝備加成 AC=%d MR=%d", p.AC, p.BaseMR)
	}
	p.Level = 41
	SyncBaseACMR(p)
	if p.AC != 0 || p.BaseMR != 25+15+20 {
		t.Fatalf("41 級 AC=%d MR=%d", p.AC, p.BaseMR)
	}

	acCases := []struct{ level, dex, want int16 }{
		{40, 9, -5}, {40, 12, -5}, {40, 15, -6}, {40, 17, -8}, {40, 18, -10},
	}
	for _, c := range acCases {
		if got := baseACAdjust(c.level, c.dex); got != c.want {
			t.Errorf("等級 %d 敏捷 %d：%d，要 %d", c.level, c.dex, got, c.want)
		}
	}
	mrCases := map[int16]int16{14: 0, 16: 3, 17: 6, 23: 47, 29: 50, 34: 52, 39: 55, 43: 59, 46: 62, 49: 64, 50: 65, 60: 65}
	for wis, want := range mrCases {
		if got := statMR(wis); got != want {
			t.Errorf("精神 %d：%d，要 %d", wis, got, want)
		}
	}
	if BaseMR(&world.PlayerInfo{ClassType: 9, Level: 2}) != 1 {
		t.Fatal("未知職業只算等級")
	}
}
