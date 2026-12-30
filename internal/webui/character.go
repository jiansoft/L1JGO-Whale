package webui

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/l1jgo/server/internal/charcalc"
)

type itemView struct {
	Slot     string
	Name     string
	Category string
	Count    int32
	Notes    string
	Equipped bool
	Icon     int32 // 0 = 沒有圖示
	Tip      *tooltip
	slotID   int16
	Group    string // 道具分類代號（倉庫篩選用）
	RowID    int32  // 倉庫列編號（刪除用）；其他清單為 0
}

// displayName 組出 "+7 長劍" 形式；未鑑定的道具照樣顯示名稱（管理者視角）。
func displayName(t itemTemplate, enchant int16) string {
	if t.Category != "etc" && enchant != 0 {
		return fmt.Sprintf("%+d %s", enchant, t.Name)
	}
	return t.Name
}

// itemNotes 列出祝福/詛咒、未鑑定、耐久、次數、屬性衝裝。
// bless 對齊 Java/DB 慣例：0=祝福、1=普通、2=詛咒。
func itemNotes(bless int16, identified bool, durability, charge, attrKind, attrLevel int16) string {
	var notes []string
	switch bless {
	case 0:
		notes = append(notes, "祝福")
	case 2:
		notes = append(notes, "詛咒")
	}
	if !identified {
		notes = append(notes, "未鑑定")
	}
	if durability > 0 {
		notes = append(notes, fmt.Sprintf("損壞 %d", durability))
	}
	if charge > 0 {
		notes = append(notes, fmt.Sprintf("次數 %d", charge))
	}
	if attrLevel > 0 {
		notes = append(notes, fmt.Sprintf("屬性 %d / %d 階", attrKind, attrLevel))
	}
	return strings.Join(notes, "、")
}

type statRow struct {
	Name              string
	Base, Equip, Buff int
}

func (s statRow) Total() int { return s.Base + s.Equip + s.Buff }

type buffView struct {
	Icon      int32
	SkillID   int32
	Name      string
	Remaining string
	Effects   string
}

type questView struct {
	Name         string
	Status       string
	Step         int32
	Kills, Items int32
}

type petView struct {
	petRow
	Species      string
	HPBar, MPBar int
}

type characterPage struct {
	C                      character
	MapName                string
	ExpPercent             string
	ExpBar, HPBar, MPBar   int
	FoodBar                int
	Weight, MaxWeight      int64
	WeightBar              int
	WeightPercent          int
	WeightState            string // ""、"warn" 或 "over"
	WeightNote             string // ""、"無法自然回復" 或 "超重（無法攻擊／施法）"
	TotalMaxHP, TotalMaxMP int
	Stats                  []statRow
	Extra                  []statRow  // 只來自裝備/buff 的數值（資料庫沒有存基礎值）
	ElemResists            []statRow  // 屬性抗性（裝備加成）
	StatusResists          []statRow  // 狀態抗性（裝備加成）
	Equipped               []itemView // 依部位排序，空部位 Name 為空字串
	EquippedCount          int
	Doll                   [15]dollCell // 裝備視窗 3×5 格
	DollStrip              []dollCell   // 裝備視窗底部一排
	Bag                    []itemView
	Warehouse              []itemView
	WarehouseGroups        []groupChip
	ID                     int32
	BackURL                string
	BackTarget             string
	Add                    *addItemForm // nil = 未啟用新增功能
	Edit                   *statForm    // nil = 未啟用修改功能
	Ban                    *banForm     // nil = 未啟用封鎖功能
	BuffEdit               *buffForm    // nil = 未啟用或腳本未載入
	Buffs                  []buffView
	Spells                 []string
	Quests                 []questView
	Pets                   []petView
}

func barPercent(cur, top int) int {
	if top <= 0 {
		return 0
	}
	return min(max(cur*100/top, 0), 100)
}

func buildCharacterPage(gd *gameData, c character, inv []itemRow, wh []warehouseRow,
	buffs []buffRow, quests []questRow, pets []petRow,
) characterPage {
	p := characterPage{C: c, MapName: lookup(gd.maps, int32(c.MapID)), BackURL: "/characters"}
	if pct, ok := gd.expPercent(int(c.Level), c.Exp); ok {
		p.ExpPercent = fmt.Sprintf("%.2f%%", pct)
		p.ExpBar = min(max(int(pct+0.5), 0), 100)
	}

	var eq itemTemplate // 借用欄位當作裝備加成累計
	var eqAC int
	var totalWeight int64
	for _, row := range inv {
		t := gd.item(row.ItemID)
		if t.Weight > 0 {
			w := int64(row.Count) * int64(t.Weight) / 1000
			if w < 1 {
				w = 1
			}
			totalWeight += w
		}
		v := itemView{
			Name: displayName(t, row.Enchant), Category: t.Category, Count: row.Count, Equipped: row.Equipped,
			Notes:  itemNotes(row.Bless, row.Identified, row.Durability, row.Charge, row.AttrKind, row.AttrLevel),
			slotID: row.Slot, Icon: t.InvGfx,
			RowID: row.ID, Group: groupOf(t),
		}
		v.Tip = buildTooltip(t, row.Enchant, row.Bless, v.Notes)
		if !row.Equipped {
			p.Bag = append(p.Bag, v)
			continue
		}
		v.Slot = slotNames[row.Slot]
		if v.Slot == "" {
			v.Slot = fmt.Sprintf("欄位 %d", row.Slot)
		}
		p.Equipped = append(p.Equipped, v)

		eq.AddStr += t.AddStr
		eq.AddDex += t.AddDex
		eq.AddCon += t.AddCon
		eq.AddWis += t.AddWis
		eq.AddInt += t.AddInt
		eq.AddCha += t.AddCha
		eq.AddHP += t.AddHP
		eq.AddMP += t.AddMP
		eq.AddSP += t.AddSP
		eq.AddHPR += t.AddHPR
		eq.AddMPR += t.AddMPR
		eq.HitModifier += t.HitModifier
		eq.DmgModifier += t.DmgModifier
		eq.WeightReduction += t.WeightReduction
		eq.DefFire += t.DefFire
		eq.DefWater += t.DefWater
		eq.DefWind += t.DefWind
		eq.DefEarth += t.DefEarth
		eq.RegistStun += t.RegistStun
		eq.RegistStone += t.RegistStone
		eq.RegistSleep += t.RegistSleep
		eq.RegistFreeze += t.RegistFreeze
		eq.RegistSustain += t.RegistSustain
		eq.RegistBlind += t.RegistBlind
		eq.MDef += t.MDef
		if t.Category == "armor" {
			eqAC += t.AC
			// 飾品不加衝裝值（對齊 equip.go calcEquipStats）
			if !isAccessory(t.Type) {
				eqAC -= int(row.Enchant)
			}
		}
	}
	p.EquippedCount = len(p.Equipped)
	// 沒裝備的部位也要列出
	used := map[int16]bool{}
	for _, v := range p.Equipped {
		used[v.slotID] = true
	}
	done := map[int32]bool{}
	for _, q := range quests {
		done[q.QuestID] = q.Step == questDoneStep
	}
	for id, name := range slotNames {
		if !used[id] && slotOpen(id, done) {
			p.Equipped = append(p.Equipped, itemView{Slot: name, slotID: id})
		}
	}
	slices.SortStableFunc(p.Equipped, func(a, b itemView) int { return int(a.slotID) - int(b.slotID) })
	p.Doll, p.DollStrip = buildDoll(p.Equipped, done)

	var bf struct{ str, dex, con, wis, intel, cha, hp, mp, ac, hit, dmg, sp, mr int }
	var hasWeightBuff bool
	for _, b := range buffs {
		if b.SkillID == 14 {
			hasWeightBuff = true
		}
		bf.str += int(b.Str)
		bf.dex += int(b.Dex)
		bf.con += int(b.Con)
		bf.wis += int(b.Wis)
		bf.intel += int(b.Intel)
		bf.cha += int(b.Cha)
		bf.hp += int(b.MaxHP)
		bf.mp += int(b.MaxMP)
		bf.ac += int(b.AC)
		bf.hit += int(b.Hit)
		bf.dmg += int(b.Dmg)
		bf.sp += int(b.SP)
		bf.mr += int(b.MR)
		p.Buffs = append(p.Buffs, buffView{
			SkillID: b.SkillID, Name: gd.buffName(b.SkillID), Remaining: formatSeconds(b.Remaining), Effects: buffEffects(b),
		})
	}

	p.Stats = []statRow{
		{"力量", int(c.Str), eq.AddStr, bf.str},
		{"敏捷", int(c.Dex), eq.AddDex, bf.dex},
		{"體質", int(c.Con), eq.AddCon, bf.con},
		{"精神", int(c.Wis), eq.AddWis, bf.wis},
		{"智力", int(c.Intel), eq.AddInt, bf.intel},
		{"魅力", int(c.Cha), eq.AddCha, bf.cha},
		{"HP 上限", int(c.MaxHP), eq.AddHP, bf.hp},
		{"MP 上限", int(c.MaxMP), eq.AddMP, bf.mp},
	}
	p.TotalMaxHP = max(int(c.MaxHP)+eq.AddHP+bf.hp, int(c.HP))
	p.TotalMaxMP = max(int(c.MaxMP)+eq.AddMP+bf.mp, int(c.MP))
	p.HPBar = barPercent(int(c.HP), p.TotalMaxHP)
	p.MPBar = barPercent(int(c.MP), p.TotalMaxMP)
	p.FoodBar = barPercent(int(c.Food), 225)
	// 負重計算對齊 world.Inventory.TotalWeight / world.PlayerMaxWeight（不含娃娃等動態加成）
	totalStr := int(c.Str) + eq.AddStr + bf.str
	totalCon := int(c.Con) + eq.AddCon + bf.con
	maxWeight := int64(150 * math.Floor(0.6*float64(totalStr)+0.4*float64(totalCon)+1))
	initWeight := charcalc.InitialStatsFrom(c.InitialStats).Bonus(int(c.ClassType)).Weight * 4
	maxWeight += maxWeight * int64(eq.WeightReduction+initWeight) / 100
	if hasWeightBuff {
		maxWeight += 180
	}
	p.Weight = totalWeight
	p.MaxWeight = maxWeight
	if maxWeight > 0 {
		p.WeightPercent = int(totalWeight * 100 / maxWeight)
		p.WeightBar = min(max(p.WeightPercent, 0), 100)
	}
	switch {
	case p.WeightPercent >= 82:
		p.WeightState, p.WeightNote = "over", "超重（無法攻擊／施法）"
	case p.WeightPercent >= 50:
		p.WeightState, p.WeightNote = "warn", "無法自然回復"
	}
	p.Extra = []statRow{
		{Name: "AC", Equip: eqAC, Buff: bf.ac},
		{Name: "魔防", Equip: eq.MDef, Buff: bf.mr},
		{Name: "魔攻 SP", Equip: eq.AddSP, Buff: bf.sp},
		{Name: "命中", Equip: eq.HitModifier, Buff: bf.hit},
		{Name: "傷害", Equip: eq.DmgModifier, Buff: bf.dmg},
		{Name: "HP 回復", Equip: eq.AddHPR},
		{Name: "MP 回復", Equip: eq.AddMPR},
	}
	p.ElemResists = []statRow{
		{Name: "火", Equip: eq.DefFire},
		{Name: "水", Equip: eq.DefWater},
		{Name: "風", Equip: eq.DefWind},
		{Name: "地", Equip: eq.DefEarth},
	}
	p.StatusResists = []statRow{
		{Name: "昏迷", Equip: eq.RegistStun},
		{Name: "石化", Equip: eq.RegistStone},
		{Name: "睡眠", Equip: eq.RegistSleep},
		{Name: "寒冰", Equip: eq.RegistFreeze},
		{Name: "支撐", Equip: eq.RegistSustain},
		{Name: "暗盲", Equip: eq.RegistBlind},
	}

	groupCounts := map[string]int{}
	for _, w := range wh {
		t := gd.item(w.ItemID)
		kind := "個人倉庫"
		if w.Type == 4 {
			kind = "精靈倉庫"
		}
		p.Warehouse = append(p.Warehouse, itemView{
			RowID: w.ID, Group: groupOf(t), Slot: kind, Name: displayName(t, w.Enchant), Category: t.Category, Count: w.Count,
			Notes: itemNotes(w.Bless, w.Identified, 0, 0, 0, 0), Icon: t.InvGfx,
			Tip: buildTooltip(t, w.Enchant, w.Bless, itemNotes(w.Bless, w.Identified, 0, 0, 0, 0)),
		})
		groupCounts[groupOf(t)]++
	}
	p.WarehouseGroups = groupChips(groupCounts)
	for _, id := range c.spellIDs() {
		p.Spells = append(p.Spells, lookup(gd.skills, id))
	}
	questStatus := []string{"進行中", "已完成", "失敗"}
	for _, q := range quests {
		status := fmt.Sprintf("狀態 %d", q.Status)
		if q.Status >= 0 && int(q.Status) < len(questStatus) {
			status = questStatus[q.Status]
		}
		p.Quests = append(p.Quests, questView{lookup(gd.quests, q.QuestID), status, q.Step, q.Kills, q.Items})
	}
	for _, pet := range pets {
		p.Pets = append(p.Pets, petView{
			petRow:  pet,
			Species: lookup(gd.npcs, pet.NpcID),
			HPBar:   barPercent(int(pet.HP), max(int(pet.MaxHP), int(pet.HP))),
			MPBar:   barPercent(int(pet.MP), max(int(pet.MaxMP), int(pet.MP))),
		})
	}
	return p
}

// statusNames 是伺服器在程式碼裡定義、skill_list.yaml 沒有的狀態 ID
// （對照 internal/handler/item.go、internal/system/npc_ai.go）。
var statusNames = map[int32]string{
	1000: "勇敢藥水", 1001: "自我加速藥水", 1002: "藍色藥水", 1003: "伊娃的祝福（水中呼吸）",
	1004: "慎重藥水", 1005: "禁言", 1016: "精靈餅乾", 1017: "生命之樹果實", 1027: "三段加速",
	2999: "料理製作中", 4009: "卡瑞的祝福", 4010: "莎爾的祝福", 4011: "藥水霜化", 4012: "污濁的水流", 4013: "治癒侵蝕術",
	4018: "甘特的祝福",
	4056: "卡瑞的祝福", 4057: "莎爾的祝福", 97008: "安塔瑞斯的血痕", 97046: "法利昂的血痕",
	6683: "火龍之眼", 6684: "地龍之眼", 6685: "水龍之眼", 6686: "風龍之眼",
	6687: "生命之眼", 6688: "誕生之眼", 6689: "形象之眼",
}

func (gd *gameData) buffName(id int32) string {
	if name, ok := statusNames[id]; ok {
		return name
	}
	return lookup(gd.skills, id)
}

const questDoneStep = 255 // 對齊 world.PlayerInfo.IsQuestDone

// slotOpen 決定空部位要不要列出（已裝備的一律顯示）。
// 戒指 3/4 需完成任務 79/80（equip.go EquipArmor）；
// 符石、耳環 2、褲子、擴充欄、徽章、盾甲屬擴充部位，沒裝東西就不列。
func slotOpen(slot int16, questDone map[int32]bool) bool {
	switch slot {
	case 15:
		return questDone[79]
	case 16:
		return questDone[80]
	}
	return slot <= 14
}

func isAccessory(armorType string) bool {
	switch armorType {
	case "ring", "amulet", "belt", "earring", "earring2":
		return true
	}
	return false
}

func formatSeconds(s int32) string {
	if s <= 0 {
		return "—"
	}
	return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
}

func buffEffects(b buffRow) string {
	var out []string
	add := func(name string, v int) {
		if v != 0 {
			out = append(out, fmt.Sprintf("%s%+d", name, v))
		}
	}
	add("AC", int(b.AC))
	add("力", int(b.Str))
	add("敏", int(b.Dex))
	add("體", int(b.Con))
	add("精", int(b.Wis))
	add("智", int(b.Intel))
	add("魅", int(b.Cha))
	add("HP", int(b.MaxHP))
	add("MP", int(b.MaxMP))
	add("命中", int(b.Hit))
	add("傷害", int(b.Dmg))
	add("SP", int(b.SP))
	add("MR", int(b.MR))
	if b.PolyID > 0 {
		out = append(out, fmt.Sprintf("變身 %d", b.PolyID))
	}
	return strings.Join(out, " ")
}

// dollCell 是遊戲裡裝備視窗的一格。Item 為 nil 代表沒裝備。
type dollCell struct {
	Slot   string
	Item   *itemView
	Locked bool // 戒指 3/4 還沒完成開啟任務
}

// dollGrid 是遊戲裝備視窗的 3 欄 × 5 列部位（slot 編號，由左到右、由上到下），
// 版面取自 3.81C 客戶端的裝備視窗：耳環／頭盔／項鍊、內衣／盔甲／斗篷、手套／腰帶／臂甲、
// 戒指 1／靴子／戒指 2、戒指 3／武器／戒指 4。
var dollGrid = [15]int16{12, 1, 9, 14, 2, 6, 3, 10, 13, 7, 4, 8, 15, 11, 16}

// dollStrip 是視窗底部那一排的固定部位：符石、符石 2、盾牌、褲子。
// 其他擴充部位（耳環 2、擴充欄、徽章、盾甲）有裝東西才接在後面。
var dollStrip = []int16{17, 18, 5, 20}

// buildDoll 依 Equipped 排出裝備視窗的格子。
func buildDoll(equipped []itemView, questDone map[int32]bool) (grid [15]dollCell, strip []dollCell) {
	worn := make(map[int16]*itemView, len(equipped))
	for i := range equipped {
		if equipped[i].Name != "" {
			worn[equipped[i].slotID] = &equipped[i]
		}
	}
	cell := func(id int16) dollCell {
		c := dollCell{Slot: slotNames[id], Item: worn[id]}
		c.Locked = c.Item == nil && !slotOpen(id, questDone)
		return c
	}
	for i, id := range dollGrid {
		grid[i] = cell(id)
	}
	shown := map[int16]bool{}
	for _, id := range dollGrid {
		shown[id] = true
	}
	for _, id := range dollStrip {
		c := cell(id)
		c.Locked = false
		strip = append(strip, c)
		shown[id] = true
	}
	for id := int16(1); id <= 26; id++ {
		if !shown[id] && worn[id] != nil {
			strip = append(strip, cell(id))
		}
	}
	return grid, strip
}
