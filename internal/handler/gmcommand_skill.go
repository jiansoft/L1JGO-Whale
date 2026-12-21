package handler

import (
	"strconv"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

func gmSpell(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 1 {
		gmMsg(sess, "\\f3用法: .spell <skillID>  (0 = 學全部)")
		return
	}
	skillID, err := strconv.Atoi(args[0])
	if err != nil {
		gmMsg(sess, "\\f3無效的技能ID")
		return
	}

	if skillID == 0 {
		// Learn all skills
		count := 0
		for id := int32(1); id <= 256; id++ {
			sk := deps.Skills.Get(id)
			if sk == nil {
				continue
			}
			// Check if already known
			known := false
			for _, s := range player.KnownSpells {
				if s == id {
					known = true
					break
				}
			}
			if !known {
				player.KnownSpells = append(player.KnownSpells, id)
				count++
			}
		}
		// Send full skill list
		sendAllSpells(sess, player, deps)
		gmMsgf(sess, "已學會全部技能 (新增 %d 個)", count)
		return
	}

	sk := deps.Skills.Get(int32(skillID))
	if sk == nil {
		gmMsgf(sess, "\\f3找不到技能: %d", skillID)
		return
	}

	// Check if already known
	for _, s := range player.KnownSpells {
		if s == int32(skillID) {
			gmMsgf(sess, "已經學會技能: %s (ID:%d)", sk.Name, skillID)
			return
		}
	}

	player.KnownSpells = append(player.KnownSpells, int32(skillID))

	// Send updated skill list
	sendAllSpells(sess, player, deps)
	gmMsgf(sess, "已學會技能: %s (ID:%d)", sk.Name, skillID)
}

// sendAllSpells re-sends the complete spell list to the client.
func sendAllSpells(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	if deps.Skills == nil {
		return
	}
	var spells []*data.SkillInfo
	for _, sid := range player.KnownSpells {
		if sk := deps.Skills.Get(sid); sk != nil {
			spells = append(spells, sk)
		}
	}
	sendSkillList(sess, spells)
}

// classSkillLevels maps ClassType → SkillLevel ranges for that class.
// L1J skill_level groups:
//
//	1-10  = Wizard    11-12 = Royal(Prince)
//	13-14 = Dark Elf  15    = Knight
//	17-22 = Elf       23-25 = Dragon Knight
//	26-28 = Illusionist
var classSkillLevels = map[int16][]int{
	0: {11, 12},                        // Prince/Royal
	1: {15},                            // Knight
	2: {17, 18, 19, 20, 21, 22},        // Elf
	3: {1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, // Wizard
	4: {13, 14},                        // Dark Elf
	5: {23, 24, 25},                    // Dragon Knight
	6: {26, 27, 28},                    // Illusionist
}

func gmAllSkill(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	levels, ok := classSkillLevels[player.ClassType]
	if !ok {
		gmMsg(sess, "\\f3未知的職業類型")
		return
	}

	levelSet := make(map[int]bool, len(levels))
	for _, lv := range levels {
		levelSet[lv] = true
	}

	// Build set of already known spells
	knownSet := make(map[int32]bool, len(player.KnownSpells))
	for _, sid := range player.KnownSpells {
		knownSet[sid] = true
	}

	count := 0
	for _, sk := range deps.Skills.All() {
		if sk.Name == "none" || sk.Name == "" {
			continue
		}
		if !levelSet[sk.SkillLevel] {
			continue
		}
		if knownSet[sk.SkillID] {
			continue
		}
		player.KnownSpells = append(player.KnownSpells, sk.SkillID)
		knownSet[sk.SkillID] = true
		count++
	}

	sendAllSpells(sess, player, deps)

	classNames := []string{"王族", "騎士", "精靈", "法師", "黑暗精靈", "龍騎士", "幻術師"}
	gmMsgf(sess, "已學會 %s 全部技能 (新增 %d 個)", classNames[player.ClassType], count)
}
