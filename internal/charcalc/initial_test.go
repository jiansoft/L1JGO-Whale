package charcalc

import (
	"slices"
	"testing"
)

// 對照 l1j-tw resetOriginal*：每個字串是一個職業（王族、騎士、妖精、法師、黑妖、龍騎士、幻術師）
// 能力 7～18 時的加成。l1j-tw 超過門檻後變回 0 的幾格，這裡維持前一階。
func TestInitialBonusTables(t *testing.T) {
	for _, tt := range []struct {
		name  string
		steps classSteps
		want  [7]string
	}{
		{"升級血量", hpupSteps, [7]string{"000001122333", "000000001133", "000000111112", "000000011222", "000112222222", "000000001133", "000000112222"}},
		{"升級魔力", mpupSteps, [7]string{"000000000111", "000000000000", "000000011122", "000000111122", "000001111111", "000000111222", "000000111222"}},
		{"力量負重", strWeightReductionSteps, [7]string{"000000011122", "000000000000", "000000000222", "001111111111", "000000222333", "000000000111", "000000000001"}},
		{"傷害", dmgupSteps, [7]string{"000000001112", "000000000002", "000001122222", "000112222222", "000000011112", "000000001113", "000000112222"}},
		{"體質負重", conWeightReductionSteps, [7]string{"000011111111", "000000001111", "000000002222", "000000112222", "001111111111", "000000000000", "000000000012"}},
		{"弓傷害", bowDmgupSteps, [7]string{"000000111111", "000000000000", "000000022233", "000000000000", "000000000002", "000000000000", "000000000000"}},
		{"命中", hitupSteps, [7]string{"000000000111", "000000000022", "000000112222", "000011222222", "000000001112", "000000011133", "000001122344"}},
		{"弓命中", bowHitupSteps, [7]string{"000000000000", "000000000000", "000000222333", "000000000000", "000000000012", "000000000000", "000000000000"}},
		{"抗魔", mrSteps, [7]string{"000001122222", "000112222222", "000000111222", "000000001111", "000011123444", "000000022222", "000000002224"}},
		{"魔法命中", magicHitSteps, [7]string{"000001122222", "000112222222", "000000112222", "000000011111", "000001122222", "000002233444", "000000111111"}},
		{"魔法爆擊", magicCriticalSteps, [7]string{"000000000000", "000000000000", "000000022444", "000000002468", "000000000000", "000000000000", "000000000000"}},
		{"省魔", magicConsumeReductionSteps, [7]string{"000011222222", "001122222222", "000000000000", "000000000000", "000000112222", "000000000000", "000000012222"}},
		{"魔法傷害", magicDamageSteps, [7]string{"000000000000", "000000000000", "000000000000", "000000111111", "000000000000", "000000112233", "000000000122"}},
		{"防禦", acSteps, [7]string{"000001112233", "000000113333", "000000001112", "011222222222", "000000000011", "000001122222", "000011222222"}},
		{"遠距離迴避", erSteps, [7]string{"000000011223", "000000011333", "000000000000", "001122222222", "000000000222", "000000112222", "000001122222"}},
		{"回血", hprSteps, [7]string{"000000112234", "000000000224", "000000011233", "000000000012", "000011222222", "000000000113", "000000011222"}},
		{"回魔", mprSteps, [7]string{"000000112222", "000011222222", "000000001112", "000000011223", "000000111111", "000000001122", "000000011122"}},
	} {
		for class, want := range tt.want {
			var got []byte
			for stat := int16(7); stat <= 18; stat++ {
				got = append(got, byte('0'+tt.steps.at(class, stat)))
			}
			if string(got) != want {
				t.Errorf("%s 職業 %d：%s，應為 %s", tt.name, class, got, want)
			}
		}
	}
}

func TestInitialBonus(t *testing.T) {
	knight := InitialStats{Str: 18, Dex: 13, Con: 16, Wis: 10, Cha: 12, Int: 9}
	want := InitialBonus{LevelHP: 1, Weight: 1, Hit: 2, Dmg: 2, MPSaving: 1, MR: 1, AC: 1, HPR: 2}
	if got := knight.Bonus(classKnight); got != want {
		t.Errorf("騎士的加成 %+v，應為 %+v", got, want)
	}
	if got := (InitialStats{Str: 20, Con: 18, Int: 12, Dex: 16, Wis: 13}).Bonus(classKnight); got.Dmg != 4 || got.Hit != 4 || got.MagicHit != 2 || got.ER != 3 {
		t.Errorf("騎士最高的加成 %+v", got)
	}
	for class := range 7 { // 沒有紀錄的舊角色、只有職業預設值的角色
		if got := (InitialStats{}).Bonus(class); got != (InitialBonus{}) {
			t.Errorf("職業 %d 沒有紀錄時不應有加成：%+v", class, got)
		}
	}
	if got := knight.Bonus(99); got != (InitialBonus{}) {
		t.Errorf("不存在的職業 %+v", got)
	}

	if got := InitialStatsFrom(knight.Values()); got != knight {
		t.Errorf("存取後 %+v", got)
	}
	if got := (InitialStats{}).Values(); got == nil || len(got) != 0 {
		t.Errorf("沒有紀錄時應存空陣列 %v", got)
	}
	if got := InitialStatsFrom([]int16{1, 2}); got != (InitialStats{}) {
		t.Errorf("數量不對時當作沒有紀錄 %+v", got)
	}
}

func TestInitialBonusRaisesLevelUpAndRegen(t *testing.T) {
	bonus := InitialBonus{LevelHP: 3, LevelMP: 2}
	var hp, mp []int
	for range 2000 {
		up := bonus.LevelUp(classKnight, 18, 9)
		hp, mp = append(hp, up.HP), append(mp, up.MP)
	}
	if slices.Min(hp) != 17+3+3 || slices.Max(hp) != 18+3+3 { // 騎士 17～18、體質 18 多 3、創角多 3
		t.Errorf("升級血量 %d～%d", slices.Min(hp), slices.Max(hp))
	}
	if slices.Min(mp) != 0+2 || slices.Max(mp) != 2+2 {
		t.Errorf("升級魔力 %d～%d", slices.Min(mp), slices.Max(mp))
	}

	// 肚子餓時創角加成也沒有作用，扣血的裝備照扣
	if got := HPRegenAmount(HPRegenContext{Level: 1, Food: 10, HPR: -3, InitialHPR: 4}); got != 1+4-3 {
		t.Errorf("回血 %d", got)
	}
	if got := HPRegenAmount(HPRegenContext{Level: 1, Food: 1, HPR: -3, InitialHPR: 4}); got != -3 {
		t.Errorf("肚子餓時回血 %d", got)
	}
	if got := MPRegenAmount(MPRegenContext{Wis: 17, Food: 10, InitialMPR: 2}); got != 5 {
		t.Errorf("回魔 %d", got)
	}
}
