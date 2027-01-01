package data

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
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
	Name     string          `yaml:"name,omitempty"`          // 客戶端送來的動作字串，內層節點則先比對大小寫相同的，再忽略大小寫
	Names    []string        `yaml:"names,omitempty,flow"`    // 多個動作字串共用同一個節點
	NpcIDs   []int32         `yaml:"npc_ids,omitempty,flow"`  // 限定的 NPC
	ItemIDs  []int32         `yaml:"item_ids,omitempty,flow"` // 使用這些道具時執行（只用於 items 的最外層）
	Area     *NpcScriptArea  `yaml:"area,omitempty,flow"`     // 玩家所在範圍
	LevelMin int16           `yaml:"level_min,omitempty"`     // 最低等級
	LevelMax int16           `yaml:"level_max,omitempty"`     // 最高等級
	Class    string          `yaml:"class,omitempty"`         // 職業代號，任一符合即可：P 王族 K 騎士 E 妖精 W 法師 D 黑妖 R 龍騎 I 幻術
	Quest    *NpcScriptQuest `yaml:"quest,omitempty,flow"`    // 任務進度
	When     string          `yaml:"when,omitempty"`          // 條件運算式，見 scriptVarNames

	// 執行內容（由上到下）。take 或 give 做不到時整個腳本中止，後面的步驟都不執行。
	Take    []NpcScriptItem `yaml:"take,omitempty,flow"`    // 收走道具，數量不足就中止
	Give    []NpcScriptItem `yaml:"give,omitempty,flow"`    // 給予道具，背包放不下就中止
	Refill  []NpcScriptItem `yaml:"refill,omitempty,flow"`  // 把道具補到指定數量
	Sell    []NpcScriptItem `yaml:"sell,omitempty,flow"`    // 把身上全部的這些道具換成金幣，amount 為單價
	Discard []int32         `yaml:"discard,omitempty,flow"` // 清掉身上全部的這些道具，沒有也不影響
	Charge  *NpcScriptItem  `yaml:"charge,omitempty,flow"`  // 把道具的使用次數補到 amount
	Heal    bool            `yaml:"heal,omitempty"`         // HP、MP 全滿

	Follow       int32              `yaml:"follow,omitempty"`       // NPC 變成這個編號的跟隨者，見 NpcEscort
	Haste        int                `yaml:"haste,omitempty"`        // 加速秒數
	Buffs        []int32            `yaml:"buffs,omitempty,flow"`   // 施放輔助魔法
	Bless        *NpcScriptBless    `yaml:"bless,omitempty,flow"`   // 特殊祝福、烙印與道具的狀態
	Poly         *NpcScriptPoly     `yaml:"poly,omitempty,flow"`    // 變身
	Exp          int32              `yaml:"exp,omitempty"`          // 經驗值
	NextExp      bool               `yaml:"next_exp,omitempty"`     // 給予升到下一級的經驗值
	SetKarma     *int32             `yaml:"set_karma,omitempty"`    // 直接設定友好度
	Karma        int32              `yaml:"karma,omitempty"`        // 增減友好度（乘以倍率）
	Contribution int32              `yaml:"contribution,omitempty"` // 增加村莊貢獻度
	Pet          *NpcScriptPet      `yaml:"pet,omitempty,flow"`     // 給予寵物項圈
	Party        []NpcScriptMember  `yaml:"party,omitempty"`        // 身邊的隊友一起傳送，缺一位就中止
	Busy         int                `yaml:"busy,omitempty"`         // NPC 休息秒數，期間 busy 條件成立
	Special      string             `yaml:"special,omitempty"`      // 程式處理的特殊效果，做不到就中止
	Summon       *NpcScriptSummon   `yaml:"summon,omitempty,flow"`  // 在玩家身邊召喚怪物
	Effect       *NpcScriptEffect   `yaml:"effect,omitempty,flow"`  // 播放特效
	Sound        uint16             `yaml:"sound,omitempty"`        // 播放音效
	UseUp        bool               `yaml:"use_up,omitempty"`       // 消耗一個正在使用的道具
	Msg          uint16             `yaml:"msg,omitempty"`          // 系統訊息編號
	acts         bool               // 有子節點以外的執行內容，或是沒有子節點
	Make         *NpcScriptMake     `yaml:"make,omitempty"`
	Teleport     *NpcScriptTeleport `yaml:"teleport,omitempty,flow"`
	SetQuest     *NpcScriptQuest    `yaml:"set_quest,omitempty,flow"`
	Html         *NpcScriptHtml     `yaml:"html,omitempty,flow"`
	First        []NpcScript        `yaml:"first,omitempty"` // 只執行第一個符合條件的
	Do           []NpcScript        `yaml:"do,omitempty"`    // 執行所有符合條件的

	cond scriptCond
}

// NpcScriptQuest 是任務編號與步驟（0=未開始、255=完成）。
type NpcScriptQuest struct {
	ID   int32 `yaml:"id"`
	Step int32 `yaml:"step"`
	Back bool  `yaml:"back,omitempty"` // 設定步驟時允許退回較早的步驟，用於放棄或重來
}

// NpcScriptHtml 是要顯示的客戶端對話頁；ID 空字串代表關閉視窗。
type NpcScriptHtml struct {
	ID   string   `yaml:"id"`             // 結尾可用 {a-b} 代表隨機編號，例如 horosa{1-100}
	Args []string `yaml:"args,omitempty"` // 可用 $name（玩家名稱）與 $karma（友好度百分比）
}

// NpcScriptPoly 是變身圖形；PolyID 0 代表解除變身，Range > 1 時從 PolyID 起隨機挑一個。
type NpcScriptPoly struct {
	PolyID  int32 `yaml:"id"`
	Range   int   `yaml:"range,omitempty"`
	Seconds int   `yaml:"seconds,omitempty"`
	Cause   int   `yaml:"cause,omitempty"` // PolyCause 的位元，省略為 PolyCauseNPC
}

// NpcScriptArea 是地圖上的長方形範圍；座標全為 0 代表整張地圖。
type NpcScriptArea struct {
	MapID int16 `yaml:"map_id"`
	X1    int32 `yaml:"x1,omitempty"`
	Y1    int32 `yaml:"y1,omitempty"`
	X2    int32 `yaml:"x2,omitempty"`
	Y2    int32 `yaml:"y2,omitempty"`
}

// contains 檢查玩家是否在範圍內。
func (a *NpcScriptArea) contains(vars ScriptVars) bool {
	if vars.ScriptValue("map", 0) != int64(a.MapID) {
		return false
	}
	x, y := vars.ScriptValue("x", 0), vars.ScriptValue("y", 0)
	return a.X2 == 0 || x >= int64(a.X1) && x <= int64(a.X2) && y >= int64(a.Y1) && y <= int64(a.Y2)
}

// NpcScriptSummon 是召喚的怪物；Seconds 0 代表打倒前都不會消失。
type NpcScriptSummon struct {
	NpcID   int32 `yaml:"npc_id"`
	Seconds int   `yaml:"seconds,omitempty"`
}

// NpcScriptEffect 是特效編號；Range > 1 時從 ID 起隨機挑一個。
type NpcScriptEffect struct {
	ID    int32 `yaml:"id"`
	Range int   `yaml:"range,omitempty"`
}

// NpcScriptBless 是以狀態編號記錄的祝福、烙印或道具效果；SkillID 0 代表使用中的道具編號。
type NpcScriptBless struct {
	SkillID int32 `yaml:"id,omitempty"`
	Seconds int   `yaml:"seconds"`
}

// NpcScriptPet 是購買的寵物。
type NpcScriptPet struct {
	NpcID int32 `yaml:"npc_id"`
	Level int16 `yaml:"level"`
}

// NpcScriptTeleport 是傳送目的地與費用。
type NpcScriptTeleport struct {
	X       int32 `yaml:"x"`
	Y       int32 `yaml:"y"`
	MapID   int16 `yaml:"map_id"`
	Heading int16 `yaml:"heading"`
	Price   int32 `yaml:"price,omitempty"`
	Clan    bool  `yaml:"clan,omitempty"` // 3 格內的血盟成員一起傳送
}

// NpcScriptMember 是要一起傳送的一位隊友。
type NpcScriptMember struct {
	When     string            `yaml:"when"`
	Teleport NpcScriptTeleport `yaml:"teleport,flow"`

	cond scriptCond
}

// Accepts 檢查玩家是否符合這個位置的條件。
func (m *NpcScriptMember) Accepts(vars ScriptVars) bool { return m.cond(vars) != 0 }

// NpcEscort 是護送任務：跟隨者走到目的地 NPC 附近就執行 arrive（Java: L1FollowerInstance）。
type NpcEscort struct {
	NpcID     int32     `yaml:"npc_id"`     // 跟隨者
	OwnerHtml string    `yaml:"owner_html"` // 帶路的玩家點擊時的對話頁
	OtherHtml string    `yaml:"other_html"` // 其他玩家點擊時的對話頁
	To        int32     `yaml:"to"`         // 目的地 NPC
	Range     int32     `yaml:"range"`      // 玩家與跟隨者要靠近到幾格內
	Arrive    NpcScript `yaml:"arrive"`
}

// NpcScriptItem 是道具與數量。
type NpcScriptItem struct {
	ItemID  int32 `yaml:"item_id"`
	Amount  int32 `yaml:"amount"`
	Enchant int8  `yaml:"enchant,omitempty"` // 收走的道具要剛好是這個強化值
}

// NpcScriptMake 用材料交換道具（Java: L1NpcMakeItemAction）。
type NpcScriptMake struct {
	AmountInputable bool            `yaml:"amount_inputable,omitempty"` // 材料夠做多份時詢問數量
	Items           []NpcScriptItem `yaml:"items,flow"`
	Materials       []NpcScriptItem `yaml:"materials,flow"`
	Succeed         []NpcScript     `yaml:"succeed,omitempty"`
	Fail            []NpcScript     `yaml:"fail,omitempty"`
}

// npcScriptClasses 把職業代號對應到條件運算式的變數。
var npcScriptClasses = map[rune]string{
	'P': "royal", 'K': "knight", 'E': "elf", 'W': "wizard", 'D': "darkelf", 'R': "dragonknight", 'I': "illusionist",
}

// Accepts 檢查動作名稱以外的條件。
func (s *NpcScript) Accepts(npcID int32, vars ScriptVars) bool {
	if len(s.NpcIDs) > 0 && !slices.Contains(s.NpcIDs, npcID) {
		return false
	}
	level := vars.ScriptValue("level", 0)
	if level < int64(s.LevelMin) || s.LevelMax > 0 && level > int64(s.LevelMax) {
		return false
	}
	if s.Class != "" && !strings.ContainsFunc(s.Class, func(c rune) bool { return vars.ScriptValue(npcScriptClasses[c], 0) != 0 }) {
		return false
	}
	if s.Quest != nil {
		step := vars.ScriptValue("quest", s.Quest.ID)
		if s.Quest.Step == QuestStepInProgress {
			if step <= 0 {
				return false
			}
		} else if step != int64(s.Quest.Step) {
			return false
		}
	}
	if s.Area != nil && !s.Area.contains(vars) {
		return false
	}
	return s.cond == nil || s.cond(vars) != 0
}

// NpcScriptTable 索引對話與動作腳本。
type NpcScriptTable struct {
	byName map[string][]*NpcScript // 有動作名稱的腳本，同名的先符合條件的先用
	byNpc  map[int32]*NpcScript    // 以 NPC 為單位的動作腳本，動作名稱寫在內層節點
	talks  map[int32]*NpcScript    // 點擊 NPC 時決定對話頁
	escort map[int32]*NpcEscort    // 以跟隨者的 NPC 編號為鍵
	items  itemScripts
	count  int
}

// NpcScriptFile 是腳本檔的內容。
type NpcScriptFile struct {
	Scripts  []NpcScript   `yaml:"scripts,omitempty"`
	Talks    []NpcScript   `yaml:"talks,omitempty"`
	Escorts  []NpcEscort   `yaml:"escorts,omitempty"`
	Items    []NpcScript   `yaml:"items,omitempty"`
	Combines []ItemCombine `yaml:"combines,omitempty"`
}

// NewNpcScriptTable 建立腳本表，並檢查名稱、NPC、職業代號與條件運算式都有效。
func NewNpcScriptTable(file NpcScriptFile) (*NpcScriptTable, error) {
	t := &NpcScriptTable{
		byName: make(map[string][]*NpcScript),
		byNpc:  make(map[int32]*NpcScript),
		talks:  make(map[int32]*NpcScript),
		escort: make(map[int32]*NpcEscort),
		count:  len(file.Scripts) + len(file.Talks) + len(file.Items),
	}
	var err error
	if t.items, err = newItemScripts(file.Items, file.Combines); err != nil {
		return nil, err
	}
	for i := range file.Scripts {
		s := &file.Scripts[i]
		if err := s.prepare(); err != nil {
			return nil, fmt.Errorf("第 %d 個 NPC 腳本 %q %v: %w", i+1, s.Name, s.NpcIDs, err)
		}
		if s.Name != "" {
			t.byName[s.Name] = append(t.byName[s.Name], s)
			continue
		}
		if err := indexByNpc(t.byNpc, s); err != nil {
			return nil, err
		}
	}
	for i := range file.Talks {
		s := &file.Talks[i]
		if err := s.prepare(); err != nil {
			return nil, fmt.Errorf("第 %d 個 NPC 對話 %v: %w", i+1, s.NpcIDs, err)
		}
		if err := indexByNpc(t.talks, s); err != nil {
			return nil, err
		}
	}
	for i := range file.Escorts {
		e := &file.Escorts[i]
		if err := e.Arrive.prepare(); err != nil {
			return nil, fmt.Errorf("護送 NPC %d: %w", e.NpcID, err)
		}
		t.escort[e.NpcID] = e
	}
	return t, nil
}

func indexByNpc(index map[int32]*NpcScript, s *NpcScript) error {
	if len(s.NpcIDs) == 0 {
		return errors.New("NPC 腳本要有動作名稱或 npc_ids")
	}
	for _, id := range s.NpcIDs {
		if index[id] != nil {
			return fmt.Errorf("NPC %d 的腳本重複", id)
		}
		index[id] = s
	}
	return nil
}

// prepare 檢查節點與所有子節點，並編譯條件運算式。
func (s *NpcScript) prepare() error {
	for _, c := range s.Class {
		if npcScriptClasses[c] == "" {
			return fmt.Errorf("職業代號 %q 無效", s.Class)
		}
	}
	if s.When != "" {
		cond, err := compileScriptCond(s.When)
		if err != nil {
			return err
		}
		s.cond = cond
	}
	for i := range s.Party {
		cond, err := compileScriptCond(s.Party[i].When)
		if err != nil {
			return err
		}
		s.Party[i].cond = cond
	}
	content := *s
	content.Name, content.Names, content.NpcIDs, content.When = "", nil, nil, ""
	content.ItemIDs, content.Area = nil, nil
	content.LevelMin, content.LevelMax, content.Class, content.Quest = 0, 0, "", nil
	content.First, content.Do, content.cond = nil, nil, nil
	s.acts = len(s.First)+len(s.Do) == 0 || !reflect.DeepEqual(content, NpcScript{})
	for _, list := range s.children() {
		for i := range list {
			if err := list[i].prepare(); err != nil {
				return err
			}
		}
	}
	return nil
}

// Acts 回傳執行到這個節點是否算處理過動作；只用來分類子節點的節點不算。
func (s *NpcScript) Acts() bool { return s.acts }

func (s *NpcScript) children() [][]NpcScript {
	lists := [][]NpcScript{s.First, s.Do}
	if s.Make != nil {
		lists = append(lists, s.Make.Succeed, s.Make.Fail)
	}
	return lists
}

// LoadNpcScriptTable 依序載入多個 YAML 檔；前面的檔案優先。
func LoadNpcScriptTable(paths ...string) (*NpcScriptTable, error) {
	var all NpcScriptFile
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read npc script: %w", err)
		}
		var f NpcScriptFile
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		dec.KnownFields(true) // 欄位打錯字會讓任務少一步，載入時就要發現
		if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("parse npc script %s: %w", path, err)
		}
		all.Scripts = append(all.Scripts, f.Scripts...)
		all.Talks = append(all.Talks, f.Talks...)
		all.Escorts = append(all.Escorts, f.Escorts...)
		all.Items = append(all.Items, f.Items...)
		all.Combines = append(all.Combines, f.Combines...)
	}
	return NewNpcScriptTable(all)
}

// Find 回傳第一個名稱與條件都符合的腳本，沒有則回傳 nil（Java: NpcActionTable.get）。
func (t *NpcScriptTable) Find(name string, npcID int32, vars ScriptVars) *NpcScript {
	if t == nil {
		return nil
	}
	for _, s := range t.byName[name] {
		if s.Accepts(npcID, vars) {
			return s
		}
	}
	return nil
}

// ForNpc 回傳以 NPC 為單位的動作腳本，沒有則回傳 nil。
func (t *NpcScriptTable) ForNpc(npcID int32) *NpcScript {
	if t == nil {
		return nil
	}
	return t.byNpc[npcID]
}

// Talk 回傳點擊 NPC 時的對話腳本，沒有則回傳 nil。
func (t *NpcScriptTable) Talk(npcID int32) *NpcScript {
	if t == nil {
		return nil
	}
	return t.talks[npcID]
}

// Escort 回傳跟隨者的護送設定，沒有則回傳 nil。
func (t *NpcScriptTable) Escort(npcID int32) *NpcEscort {
	if t == nil {
		return nil
	}
	return t.escort[npcID]
}

// Count 回傳腳本數量。
func (t *NpcScriptTable) Count() int {
	if t == nil {
		return 0
	}
	return t.count
}

// Walk 走訪所有腳本與巢狀節點，供資料檢查使用。
func (t *NpcScriptTable) Walk(visit func(root, node *NpcScript)) {
	var walk func(root, node *NpcScript)
	walk = func(root, node *NpcScript) {
		visit(root, node)
		for _, list := range node.children() {
			for i := range list {
				walk(root, &list[i])
			}
		}
	}
	for _, scripts := range t.byName {
		for _, s := range scripts {
			walk(s, s)
		}
	}
	for _, index := range []map[int32]*NpcScript{t.byNpc, t.talks} {
		for npcID, s := range index {
			if npcID == s.NpcIDs[0] { // 多個 NPC 共用的腳本只走一次
				walk(s, s)
			}
		}
	}
	for itemID, s := range t.items.scripts {
		if itemID == s.ItemIDs[0] {
			walk(s, s)
		}
	}
}
