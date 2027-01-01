package data

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// MobSkill represents a single skill entry for an NPC.
type MobSkill struct {
	ActNo              int   `yaml:"act_no"`
	Type               int   `yaml:"type"` // 1=物理, 2=魔法, 3=召喚, 4=群體變形
	MpConsume          int   `yaml:"mp_consume"`
	TriggerRandom      int   `yaml:"trigger_random"`       // probability 0-100
	TriggerHP          int   `yaml:"trigger_hp"`           // HP% threshold (0 = always)
	TriggerCompanionHP int   `yaml:"trigger_companion_hp"` // same-family NPC HP% threshold
	TriggerRange       int   `yaml:"trigger_range"`        // negative = within N tiles
	TriggerCount       int   `yaml:"trigger_count"`        // max uses per NPC instance (0 = unlimited)
	ReuseDelay         int   `yaml:"reuse_delay"`          // milliseconds before same act_no can be reused
	SkillID            int   `yaml:"skill_id"`
	ActID              int   `yaml:"act_id"`   // animation GFX
	Leverage           int   `yaml:"leverage"` // damage multiplier (0 = use skill damage)
	GfxID              int   `yaml:"gfx_id"`
	SkillArea          int   `yaml:"skill_area"`
	Range              int   `yaml:"range"`         // yiwei physicalAttack/magic range column
	AreaWidth          int   `yaml:"area_width"`    // yiwei physicalAttack forward-box width
	AreaHeight         int   `yaml:"area_height"`   // yiwei physicalAttack forward-box depth
	ChangeTarget       int   `yaml:"change_target"` // 0=攻擊目標, 2=自己, 3=隨機
	SummonID           int32 `yaml:"summon_id"`     // 召喚 NPC ID（type 3 用）
	PolyID             int32 `yaml:"poly_id"`       // 變形 GFX ID（type 4 用）
	SummonMin          int   `yaml:"summon_min"`    // 召喚最小數量
	SummonMax          int   `yaml:"summon_max"`    // 召喚最大數量
}

type mobSkillEntry struct {
	MobID  int32      `yaml:"mob_id"`
	Skills []MobSkill `yaml:"skills"`
}

type mobSkillFile struct {
	MobSkills []mobSkillEntry `yaml:"mob_skills"`
}

// MobSkillTable holds all mob skill data indexed by NPC template ID.
type MobSkillTable struct {
	skills map[int32][]MobSkill
}

// Get returns the skill list for a mob, or nil if none defined.
func (t *MobSkillTable) Get(npcID int32) []MobSkill {
	return t.skills[npcID]
}

// Count returns the number of mobs with skill entries.
func (t *MobSkillTable) Count() int {
	return len(t.skills)
}

// LoadMobSkillTable loads mob skill data from a YAML file.
func LoadMobSkillTable(path string) (*MobSkillTable, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read mob_skill_list: %w", err)
	}
	var f mobSkillFile
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("parse mob_skill_list: %w", err)
	}
	t := &MobSkillTable{skills: make(map[int32][]MobSkill, len(f.MobSkills))}
	for _, entry := range f.MobSkills {
		t.skills[entry.MobID] = entry.Skills
	}
	return t, nil
}
