package data

import (
	"path/filepath"
	"testing"
)

func TestMobSkillYamlMatchesYiweiColumnOrderForMagicMobs(t *testing.T) {
	table, err := LoadMobSkillTable(filepath.Join("..", "..", "data", "yaml", "mob_skill_list.yaml"))
	if err != nil {
		t.Fatalf("載入 mob_skill_list.yaml 失敗: %v", err)
	}

	fox := table.Get(45694) // 高等狐狸
	if len(fox) != 2 {
		t.Fatalf("45694 應有 2 筆 yiwei mob skill，got=%d", len(fox))
	}
	if fox[0].Type != 1 || fox[0].TriggerRandom != 25 || fox[0].TriggerRange != -14 ||
		fox[0].ChangeTarget != 0 || fox[0].Range != 1 || fox[0].AreaWidth != 0 ||
		fox[0].AreaHeight != 0 || fox[0].ActID != 1 {
		t.Fatalf("45694 act01 欄位順序不符 yiwei: %+v", fox[0])
	}
	if fox[1].Type != 2 || fox[1].TriggerRandom != 25 || fox[1].TriggerRange != -14 ||
		fox[1].SkillID != 11006 || fox[1].Leverage != 0 {
		t.Fatalf("45694 魔法技能應讀入 yiwei SkillId=11006 且 leverage=0: %+v", fox[1])
	}

	harpy := table.Get(45264)
	if len(harpy) != 2 {
		t.Fatalf("45264 應有 2 筆 yiwei mob skill，got=%d", len(harpy))
	}
	if harpy[0].Type != 2 || harpy[0].SkillID != 28 || harpy[0].TriggerRandom != 25 {
		t.Fatalf("45264 吸血鬼之吻欄位順序不符 yiwei: %+v", harpy[0])
	}
	if harpy[1].Type != 2 || harpy[1].SkillID != 33 || harpy[1].TriggerRandom != 25 {
		t.Fatalf("45264 黑闇之影欄位順序不符 yiwei: %+v", harpy[1])
	}

	darkElf := table.Get(45245)
	if len(darkElf) != 2 {
		t.Fatalf("45245 應有 2 筆 yiwei mob skill，got=%d", len(darkElf))
	}
	if darkElf[1].ActNo != 0 || darkElf[1].Type != 3 || darkElf[1].SummonID != 45244 ||
		darkElf[1].ReuseDelay != 10000 {
		t.Fatalf("45245 召喚闇之精靈應帶入 yiwei reuseDelay=10000: %+v", darkElf[1])
	}

	bear := table.Get(45040)
	if len(bear) == 0 {
		t.Fatalf("45040 應有 yiwei mob skill")
	}
	if bear[0].Type != 1 || bear[0].Range != 1 || bear[0].AreaWidth != 3 || bear[0].AreaHeight != 2 {
		t.Fatalf("45040 熊範圍物理技能應帶入 yiwei range/area_width/area_height: %+v", bear[0])
	}
}

// 奇岩地監一樓的安普與安普長老照 l1j-tw：安普不會丟石頭；安普長老在 6 格內放落石術，傷害用技能 16（10～30 點），一次 25 點魔力。
// 以前兩種都用平均 65 點、不耗魔力的石頭，12 級的小怪就能打倒三十幾級的隊伍。
func TestGiranOrcsThrowStonesLikeL1jTw(t *testing.T) {
	table, err := LoadMobSkillTable(filepath.Join("..", "..", "data", "yaml", "mob_skill_list.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if got := table.Get(45125); got != nil {
		t.Errorf("奇岩安普在 l1j-tw 沒有技能，現在有 %+v", got)
	}
	want := MobSkill{Type: 2, MpConsume: 25, TriggerRandom: 100, TriggerRange: -6, SkillID: 16, GfxID: 1161, ActID: 18}
	if got := table.Get(45168); len(got) != 1 || got[0] != want {
		t.Errorf("奇岩安普長老的落石術是 %+v，應該是 %+v", got, want)
	}
}

// 12 級以下的小怪照 l1j-tw 放魔法。以前每次出手有四分之一的機會放平均 65～85 點、不耗魔力的魔法，兩百多點血的新手一下就去掉三成。
func TestSmallMobsCastLikeL1jTw(t *testing.T) {
	table, err := LoadMobSkillTable(filepath.Join("..", "..", "data", "yaml", "mob_skill_list.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if got := table.Get(45033); got != nil {
		t.Errorf("安普在 l1j-tw 沒有技能，現在有 %+v", got)
	}
	for id, want := range map[int32]MobSkill{
		45039: {Type: 2, MpConsume: 7, TriggerRandom: 100, TriggerRange: -3, SkillID: 10, ActID: 30},                       // 貓
		45046: {Type: 2, MpConsume: 6, TriggerRandom: 100, TriggerRange: -6, SkillID: 16, ActID: 30},                       // 小獵犬
		45047: {Type: 2, MpConsume: 7, TriggerRandom: 100, TriggerRange: -6, SkillID: 7, ActID: 30},                        // 聖伯納犬
		45048: {Type: 2, MpConsume: 6, TriggerRandom: 100, TriggerRange: -6, SkillID: 15, ActID: 30},                       // 狐狸
		45049: {Type: 2, MpConsume: 8, TriggerRandom: 100, TriggerRange: -6, SkillID: 38, ActID: 30},                       // 暴走兔
		45064: {Type: 2, MpConsume: 25, TriggerRandom: 100, TriggerRange: -6, SkillID: 16, GfxID: 1161, ActID: 18},         // 安普長老
		45119: {Type: 2, TriggerRandom: 100, TriggerRange: -6, SkillID: 25, ActID: 18},                                     // 妖魔長老
		45121: {Type: 2, TriggerRandom: 100, TriggerRange: -6, SkillID: 25, ActID: 18},                                     // 妖魔法師
		46042: {Type: 2, MpConsume: 5, TriggerRandom: 50, TriggerRange: -1, Range: 1, SkillID: 15, GfxID: 6327, ActID: 18}, // 袋鼠
	} {
		if got := table.Get(id); len(got) != 1 || got[0] != want {
			t.Errorf("%d 的魔法是 %+v，應該是 %+v", id, got, want)
		}
	}
}

func TestMobSkillReferencedSkillTemplatesExistLikeYiwei(t *testing.T) {
	mobSkills, err := LoadMobSkillTable(filepath.Join("..", "..", "data", "yaml", "mob_skill_list.yaml"))
	if err != nil {
		t.Fatalf("載入 mob_skill_list.yaml 失敗: %v", err)
	}
	skills, err := LoadSkillTable(filepath.Join("..", "..", "data", "yaml", "skill_list.yaml"))
	if err != nil {
		t.Fatalf("載入 skill_list.yaml 失敗: %v", err)
	}

	// 這四筆存在於 yiwei mobskill.sql，但 yiwei skills.sql 本身沒有對應模板。
	knownMissingInYiweiSkills := map[int]bool{
		4017:  true,
		41583: true,
		41606: true,
		41607: true,
	}

	missing := make(map[int]int)
	for _, list := range mobSkills.skills {
		for _, sk := range list {
			if sk.SkillID == 0 || knownMissingInYiweiSkills[sk.SkillID] {
				continue
			}
			if skills.Get(int32(sk.SkillID)) == nil {
				missing[sk.SkillID]++
			}
		}
	}
	if len(missing) != 0 {
		t.Fatalf("mob_skill_list.yaml 引用的 yiwei 技能模板缺少 %d 種，會讓怪物退回近戰: %v", len(missing), missing)
	}
}
