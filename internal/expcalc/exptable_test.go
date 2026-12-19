package expcalc

import "testing"

func TestExpTableValues(t *testing.T) {
	for level, want := range map[int]int{
		-3: 0, 0: 0, 1: 0, 2: 125, 10: 10000, 50: 55810962, 51: 91876054,
		99: 1823000470, 100: MaxExp, 101: MaxExp, 5000: MaxExp,
	} {
		if got := ForLevel(level); got != want {
			t.Errorf("ForLevel(%d)=%d want %d", level, got, want)
		}
	}
	// 累積經驗必須嚴格遞增，否則反查等級會出錯。
	for lv := 2; lv <= MaxLevel+1; lv++ {
		if expTable[lv] <= expTable[lv-1] {
			t.Fatalf("經驗表第 %d 級 %d 未大於上一級 %d", lv, expTable[lv], expTable[lv-1])
		}
	}
	// 51 級以上每級 +36,065,092（對齊 Java ExpTable）。
	for lv := 52; lv <= MaxLevel+1; lv++ {
		if d := expTable[lv] - expTable[lv-1]; d != 36065092 {
			t.Fatalf("第 %d 級差距 %d，應為 36065092", lv, d)
		}
	}
	if expTable[MaxLevel+1] != MaxExp {
		t.Fatal("100 級的門檻就是經驗上限")
	}
}

func TestLevelFromExp(t *testing.T) {
	for exp, want := range map[int]int{
		-5: 1, 0: 1, 124: 1, 125: 2, 299: 2, 300: 3, 55810961: 49, 55810962: 50,
		1823000470: 99, MaxExp: 99, MaxExp + 1000: 99,
	} {
		if got := LevelFromExp(exp); got != want {
			t.Errorf("LevelFromExp(%d)=%d want %d", exp, got, want)
		}
	}
	for lv := 1; lv <= MaxLevel; lv++ {
		if LevelFromExp(ForLevel(lv)) != lv {
			t.Fatalf("等級 %d 的門檻經驗反查得到 %d", lv, LevelFromExp(ForLevel(lv)))
		}
	}
}

func TestDeathPenalty(t *testing.T) {
	// 10 級以下不扣；11~44 級 10%；45~48 級 9~6%；49 以上 5%。
	need := func(lv int) int { return ForLevel(lv+1) - ForLevel(lv) }
	for _, c := range []struct {
		level, permille int
	}{{11, 100}, {44, 100}, {45, 90}, {46, 80}, {47, 70}, {48, 60}, {49, 50}, {80, 50}} {
		if got, want := DeathPenalty(c.level, MaxExp), need(c.level)*c.permille/1000; got != want {
			t.Errorf("等級 %d 死亡扣經驗 %d want %d", c.level, got, want)
		}
	}
	if DeathPenalty(10, MaxExp) != 0 || DeathPenalty(-1, MaxExp) != 0 {
		t.Error("10 級以下不扣經驗")
	}
	if got := DeathPenalty(60, 7); got != 7 {
		t.Errorf("扣除量不可超過目前經驗：%d", got)
	}
	if got := DeathPenalty(60, -100); got != 0 {
		t.Errorf("經驗為負時不扣：%d", got)
	}
}

func TestResExp(t *testing.T) {
	need := func(lv int) int { return ForLevel(lv+1) - ForLevel(lv) }
	for _, c := range []struct {
		level, permille int
	}{{1, 50}, {44, 50}, {45, 45}, {46, 40}, {47, 35}, {48, 30}, {49, 25}, {98, 25}} {
		if got, want := ResExp(c.level), need(c.level)*c.permille/1000; got != want {
			t.Errorf("等級 %d 找回經驗 %d want %d", c.level, got, want)
		}
	}
	if ResExp(MaxLevel) != 0 || ResExp(150) != 0 {
		t.Error("滿級沒有可找回的經驗")
	}
}

func TestResExpCost(t *testing.T) {
	for _, c := range []struct{ level, lawful, want int }{
		{10, -1, 10000}, {10, 0, 5000}, {44, -100, 193600}, {44, 100, 96800},
		{45, -1, 405000}, {45, 32767, 202500}, {60, 0, 360000},
	} {
		if got := ResExpCost(c.level, c.lawful); got != c.want {
			t.Errorf("ResExpCost(%d,%d)=%d want %d", c.level, c.lawful, got, c.want)
		}
	}
}
