package data

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// QuestStepInProgress 用在 NpcScript.Quest 的 step：任務已開始（step > 0）即符合。
const QuestStepInProgress int32 = -1

// NpcScript 是 NPC 動作腳本的一個節點：條件全部符合才執行，執行內容可以巢狀。
// Java: L1NpcXmlAction 與它的子類別（L1NpcListedAction、L1NpcMakeItemAction…）。
type NpcScript struct {
	// 條件（零值表示不限制）
	Name     string          `yaml:"name,omitempty"`         // 客戶端送來的動作字串，大小寫需相同
	NpcIDs   []int32         `yaml:"npc_ids,omitempty,flow"` // 限定的 NPC
	LevelMin int16           `yaml:"level_min,omitempty"`    // 最低等級
	LevelMax int16           `yaml:"level_max,omitempty"`    // 最高等級
	Class    string          `yaml:"class,omitempty"`        // 職業代號，任一符合即可：P 王族 K 騎士 E 妖精 W 法師 D 黑妖 R 龍騎 I 幻術
	Quest    *NpcScriptQuest `yaml:"quest,omitempty,flow"`   // 任務進度

	// 執行內容（由上到下）
	Make     *NpcScriptMake     `yaml:"make,omitempty"`
	Teleport *NpcScriptTeleport `yaml:"teleport,omitempty,flow"`
	SetQuest *NpcScriptQuest    `yaml:"set_quest,omitempty,flow"`
	Html     *NpcScriptHtml     `yaml:"html,omitempty,flow"`
	Do       []NpcScript        `yaml:"do,omitempty"`
}

// NpcScriptQuest 是任務編號與步驟（0=未開始、255=完成）。
type NpcScriptQuest struct {
	ID   int32 `yaml:"id"`
	Step int32 `yaml:"step"`
}

// NpcScriptHtml 是要顯示的客戶端對話頁；ID 空字串代表關閉視窗。
type NpcScriptHtml struct {
	ID   string   `yaml:"id"`
	Args []string `yaml:"args,omitempty"`
}

// NpcScriptTeleport 是傳送目的地與費用。
type NpcScriptTeleport struct {
	X       int32 `yaml:"x"`
	Y       int32 `yaml:"y"`
	MapID   int16 `yaml:"map_id"`
	Heading int16 `yaml:"heading"`
	Price   int32 `yaml:"price,omitempty"`
}

// NpcScriptItem 是道具與數量。
type NpcScriptItem struct {
	ItemID int32 `yaml:"item_id"`
	Amount int32 `yaml:"amount"`
}

// NpcScriptMake 用材料交換道具（Java: L1NpcMakeItemAction）。
type NpcScriptMake struct {
	AmountInputable bool            `yaml:"amount_inputable,omitempty"` // 材料夠做多份時詢問數量
	Items           []NpcScriptItem `yaml:"items,flow"`
	Materials       []NpcScriptItem `yaml:"materials,flow"`
	Succeed         []NpcScript     `yaml:"succeed,omitempty"`
	Fail            []NpcScript     `yaml:"fail,omitempty"`
}

const npcScriptClasses = "PKEWDRI" // 位置即 PlayerInfo.ClassType

// Accepts 檢查動作名稱以外的條件。questStep 回傳玩家某任務的步驟。
func (s *NpcScript) Accepts(npcID int32, level, classType int16, questStep func(int32) int32) bool {
	if len(s.NpcIDs) > 0 && !slices.Contains(s.NpcIDs, npcID) {
		return false
	}
	if level < s.LevelMin || s.LevelMax > 0 && level > s.LevelMax {
		return false
	}
	if s.Class != "" && (classType < 0 || int(classType) >= len(npcScriptClasses) ||
		!strings.Contains(s.Class, npcScriptClasses[classType:classType+1])) {
		return false
	}
	if s.Quest != nil {
		step := questStep(s.Quest.ID)
		if s.Quest.Step == QuestStepInProgress {
			return step > 0
		}
		return step == s.Quest.Step
	}
	return true
}

// NpcScriptTable 依動作名稱索引腳本，同名的保留檔案順序，先符合條件的先用。
type NpcScriptTable struct {
	byName map[string][]*NpcScript
	count  int
}

type npcScriptFile struct {
	Scripts []NpcScript `yaml:"scripts"`
}

// NewNpcScriptTable 建立腳本表並檢查每個腳本都有動作名稱、職業代號都有效。
func NewNpcScriptTable(scripts []NpcScript) (*NpcScriptTable, error) {
	t := &NpcScriptTable{byName: make(map[string][]*NpcScript), count: len(scripts)}
	for i := range scripts {
		s := &scripts[i]
		if s.Name == "" {
			return nil, fmt.Errorf("第 %d 個 NPC 腳本沒有動作名稱", i+1)
		}
		if strings.Trim(s.Class, npcScriptClasses) != "" {
			return nil, fmt.Errorf("NPC 腳本 %q 的職業代號 %q 無效", s.Name, s.Class)
		}
		t.byName[s.Name] = append(t.byName[s.Name], s)
	}
	return t, nil
}

// LoadNpcScriptTable 依序載入多個 YAML 檔；前面的檔案優先。
func LoadNpcScriptTable(paths ...string) (*NpcScriptTable, error) {
	var all []NpcScript
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read npc script: %w", err)
		}
		var f npcScriptFile
		if err := yaml.Unmarshal(raw, &f); err != nil {
			return nil, fmt.Errorf("parse npc script %s: %w", path, err)
		}
		all = append(all, f.Scripts...)
	}
	return NewNpcScriptTable(all)
}

// Find 回傳第一個名稱與條件都符合的腳本，沒有則回傳 nil（Java: NpcActionTable.get）。
func (t *NpcScriptTable) Find(name string, npcID int32, level, classType int16, questStep func(int32) int32) *NpcScript {
	if t == nil {
		return nil
	}
	for _, s := range t.byName[name] {
		if s.Accepts(npcID, level, classType, questStep) {
			return s
		}
	}
	return nil
}

// Count 回傳腳本數量。
func (t *NpcScriptTable) Count() int {
	if t == nil {
		return 0
	}
	return t.count
}

// Walk 依序走訪所有腳本與巢狀節點，供資料檢查使用。
func (t *NpcScriptTable) Walk(visit func(root, node *NpcScript)) {
	var walk func(root *NpcScript, nodes []NpcScript)
	walk = func(root *NpcScript, nodes []NpcScript) {
		for i := range nodes {
			visit(root, &nodes[i])
			walk(root, nodes[i].Do)
			if m := nodes[i].Make; m != nil {
				walk(root, m.Succeed)
				walk(root, m.Fail)
			}
		}
	}
	for _, scripts := range t.byName {
		for _, s := range scripts {
			walk(s, []NpcScript{*s})
		}
	}
}
