package data

import "testing"

// maxClientGfx 是 13081901 客戶端動畫表的最大編號；送出更大的編號會讓客戶端存取無效記憶體而閃退。
const maxClientGfx = 12339

func TestGfxExistsInClient(t *testing.T) {
	for id, npc := range load(t, LoadNpcTable, "npc_list.yaml").templates {
		if npc.GfxID > maxClientGfx {
			t.Errorf("NPC %d 外型 %d 超出客戶端上限", id, npc.GfxID)
		}
	}
	for mob, skills := range load(t, LoadMobSkillTable, "mob_skill_list.yaml").skills {
		for _, s := range skills {
			if s.GfxID > maxClientGfx {
				t.Errorf("怪物 %d 的技能 %d 特效 %d 超出客戶端上限", mob, s.ActNo, s.GfxID)
			}
		}
	}
	for id, s := range load(t, LoadSkillTable, "skill_list.yaml").skills {
		if s.CastGfx > maxClientGfx {
			t.Errorf("技能 %d 特效 %d 超出客戶端上限", id, s.CastGfx)
		}
	}
}
