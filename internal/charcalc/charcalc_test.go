package charcalc

import (
	"math/rand"
	"testing"
)

func TestLevelUpRanges(t *testing.T) {
	rand.Seed(1)
	// 騎士 CON 18：HP = 17 + (0|1) + 3；WIS 12 → seedY 3、seedZ 1 → MP 先 1..3 + 1，再 ×2/3。
	hpSeen, mpSeen := map[int]bool{}, map[int]bool{}
	for range 2000 {
		r := LevelUp(1, 18, 12)
		if r.HP < 20 || r.HP > 21 {
			t.Fatalf("騎士 CON 18 升級 HP %d 應為 20 或 21", r.HP)
		}
		hpSeen[r.HP] = true
		mpSeen[r.MP] = true
	}
	if len(hpSeen) != 2 {
		t.Fatalf("HP 應兩種點數都會出現：%v", hpSeen)
	}
	for mp := range mpSeen {
		if mp < 1 || mp > 2 { // (2..4) × 2/3 = 1..2
			t.Fatalf("騎士 WIS 12 的升級 MP %d 超出範圍", mp)
		}
	}
	// 未知職業的基本 HP 是 10；CON 15 以下沒有加成。
	for range 200 {
		if hp := LevelUp(99, 10, 10).HP; hp < 10 || hp > 11 {
			t.Fatalf("未知職業升級 HP %d", hp)
		}
	}
	// 法師 WIS 35：seedY 5、seedZ 6 → (7..11) × 2
	for range 500 {
		if mp := LevelUp(3, 10, 35).MP; mp < 14 || mp > 22 || mp%2 != 0 {
			t.Fatalf("法師 WIS 35 的升級 MP %d", mp)
		}
	}
}

// 升級的增量不讓基礎血魔超過職業上限；已經超過的不增加，也不扣回。
func TestLevelUpWithin(t *testing.T) {
	for class, limit := range maxVitals {
		hp, mp := InitHP(class, 18), InitMP(class, 18)
		for range 400 {
			up := InitialBonus{}.LevelUpWithin(class, 18, 18, hp, mp)
			hp, mp = hp+up.HP, mp+up.MP
		}
		if hp != limit.HP || mp != limit.MP {
			t.Errorf("職業 %d 升到底是 %d/%d，上限 %+v", class, hp, mp, limit)
		}
		if up := (InitialBonus{}).LevelUpWithin(class, 18, 18, limit.HP+50, limit.MP+50); up != (LevelUpResult{}) {
			t.Errorf("職業 %d 已超過上限仍改變 %+v", class, up)
		}
	}
	// 創角加成在截到上限之後才加，只會多出一級的份
	hp, mp := maxVitals[1].HP-1, maxVitals[1].MP-1
	for range 50 {
		up := InitialBonus{LevelHP: 2, LevelMP: 1}.LevelUpWithin(1, 18, 18, hp, mp)
		hp, mp = hp+up.HP, mp+up.MP
	}
	if hp != maxVitals[1].HP+2 || mp != maxVitals[1].MP+1 {
		t.Errorf("有創角加成的騎士升到底是 %d/%d", hp, mp)
	}
	if up := (InitialBonus{}).LevelUpWithin(99, 18, 18, 1<<20, 1<<20); up.HP <= 0 {
		t.Errorf("未知職業不設上限：%+v", up)
	}
}

func TestSeedTables(t *testing.T) {
	for wis, want := range map[int]int{0: 2, 9: 3, 10: 2, 11: 2, 12: 3, 17: 3, 18: 4, 23: 4, 24: 5, 25: 4, 27: 5, 29: 4, 31: 5, 33: 4, 35: 5, 50: 5} {
		if got := seedY(wis); got != want {
			t.Errorf("seedY(%d)=%d want %d", wis, got, want)
		}
	}
	for wis, want := range map[int]int{9: 0, 10: 1, 14: 1, 15: 2, 20: 2, 21: 3, 25: 4, 29: 5, 33: 6, 80: 6} {
		if got := seedZ(wis); got != want {
			t.Errorf("seedZ(%d)=%d want %d", wis, got, want)
		}
	}
}

func TestCreateData(t *testing.T) {
	wiz := CreateData(3)
	if wiz == nil || wiz.BonusAmount != 16 || wiz.MaleGFX != 734 || len(wiz.InitialSpells) != 3 {
		t.Fatalf("法師建立資料 %+v", wiz)
	}
	wiz.InitialSpells[0] = 999
	wiz.BaseHP = 0
	if again := CreateData(3); again.InitialSpells[0] != 1 || again.BaseHP != 12 {
		t.Fatal("回傳值要是獨立副本，不可改動內建表")
	}
	if k := CreateData(1); k == nil || k.InitialSpells != nil {
		t.Fatalf("騎士沒有初始魔法 %+v", k)
	}
	if CreateData(7) != nil || CreateData(-1) != nil {
		t.Fatal("未知職業回傳 nil")
	}
	// 每個職業的能力值加配點加起來都是各職業的固定值
	if InitHP(1, 18) != 19 || InitHP(1, 14) != 18 || InitHP(1, 12) != 17 || InitHP(1, 11) != 16 || InitHP(9, 18) != 14 {
		t.Error("初始 HP 的 CON 加成錯誤")
	}
	if InitMP(3, 16) != 13 || InitMP(3, 14) != 12 || InitMP(3, 12) != 11 || InitMP(3, 11) != 10 || InitMP(9, 18) != 4 {
		t.Error("初始 MP 的 WIS 加成錯誤")
	}
}

func TestHPRegen(t *testing.T) {
	if HPRegenInterval(0, 0) != 30 || HPRegenInterval(1, 0) != 30 || HPRegenInterval(10, 0) != 3 || HPRegenInterval(99, 0) != 3 {
		t.Error("HP 回復間隔表錯誤")
	}
	if HPRegenInterval(30, 1) != 2 || HPRegenInterval(29, 1) != 3 || HPRegenInterval(30, 2) != 3 {
		t.Error("30 級以上的騎士才是 2 秒")
	}

	base := HPRegenContext{Level: 20, Con: 18, HPR: 3, Food: 10, WeightPct: 50}
	rand.Seed(2)
	for range 500 {
		if a := HPRegenAmount(base); a < 3+1 || a > 3+6 { // 擲 1..6 加裝備 HPR
			t.Fatalf("CON 18 的回復量 %d 超出 4~9", a)
		}
	}
	low := base
	low.Level, low.Con = 11, 20 // 11 級以下沒有 CON 加成
	for range 100 {
		if HPRegenAmount(low) != 4 {
			t.Fatal("11 級以下基本回復固定 1")
		}
	}
	// 飽食度太低：正的裝備回復也不算；負的（詛咒裝備）照扣
	hungry := base
	hungry.Food = 2
	if HPRegenAmount(hungry) != 0 {
		t.Error("飽食度 < 3 不回復，裝備 HPR 也不算")
	}
	hungry.HPR = -4
	if HPRegenAmount(hungry) != -4 {
		t.Error("負的裝備回復仍然扣")
	}
	// 負重 >= 120：沒有體能激發或能量激發就擋下；有的話不看飽食度
	heavy := base
	heavy.WeightPct, heavy.Food = 130, 0
	if HPRegenAmount(heavy) != 0 {
		t.Error("負重過高不回復")
	}
	heavy.HasExoticVitalize = true
	if HPRegenAmount(heavy) < 4 {
		t.Error("體能激發可繞過負重與飽食度")
	}
	heavy.HasExoticVitalize, heavy.HasAdditionalFire = false, true
	if HPRegenAmount(heavy) < 4 {
		t.Error("能量激發可繞過負重與飽食度")
	}
}

func TestMPRegen(t *testing.T) {
	for wis, want := range map[int]int{5: 1, 14: 1, 15: 2, 16: 2, 17: 3, 40: 3} {
		if got := MPRegenAmount(MPRegenContext{Wis: wis, Food: 10}); got != want {
			t.Errorf("WIS %d 回復 %d want %d", wis, got, want)
		}
	}
	// 藍色藥水：加 max(WIS, 11) - 10
	if got := MPRegenAmount(MPRegenContext{Wis: 8, Food: 10, HasBluePotion: true}); got != 1+1 {
		t.Errorf("WIS 8 藍水 %d", got)
	}
	if got := MPRegenAmount(MPRegenContext{Wis: 17, Food: 10, HasBluePotion: true, MPR: 2}); got != 3+7+2 {
		t.Errorf("WIS 17 藍水 %d", got)
	}
	if MPRegenAmount(MPRegenContext{Wis: 17, Food: 1, MPR: 5, HasBluePotion: true}) != 0 {
		t.Error("飽食度過低不回復，也不吃藍水加成")
	}
	if MPRegenAmount(MPRegenContext{Wis: 17, Food: 10, WeightPct: 120, MPR: -2}) != -2 {
		t.Error("負重過高：負的裝備回復仍然扣")
	}
	if MPRegenAmount(MPRegenContext{Wis: 17, Food: 0, WeightPct: 120, HasExoticVitalize: true}) != 3 {
		t.Error("體能激發可繞過負重")
	}
}
