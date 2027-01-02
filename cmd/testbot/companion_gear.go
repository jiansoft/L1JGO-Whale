package main

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"gopkg.in/yaml.v3"
)

// ============================================================
// 陪玩機器人的成長：買水、換裝、強化與學魔法
// ============================================================

const (
	adenaID        = 40308
	healPotionID   = 40010
	weaponScrollID = 40087
	armorScrollID  = 40074
	strongPotionID = 40011 // 強力治癒藥水
	hastePotionID  = 40013
	bravePotionID  = 40014
	lifeFruitID    = 49158 // 生命之樹果實：龍騎士與幻術師的勇敢藥水
	homeScrollID   = 40079
	arrowID        = 40743

	teleportScrollID = 40100 // 瞬間移動卷軸
	ivoryHomeID      = 40095 // 新手給的，只能回村
	ivoryTeleportID  = 40099
	ivoryHasteID     = 40030

	potionsLow  = 5   // 少於幾瓶就去補
	potionsFull = 20  // 補到幾瓶
	plentyWater = 40  // 有這麼多瓶就不用省
	heavyLoad   = 110 // 靠魔法的職業，負重（滿載 242）不超過這個值

	dealRange    = 4                // 離商人幾格內買賣，伺服器允許 5 格
	villageRange = 60               // 幾格內有藥水商人才算村莊
	shopRange    = 40               // 平常只逛幾格內的店
	shopFar      = 800              // 缺水或錢夠買好裝備時，最遠走幾格去買
	shopNear     = 250              // 快沒水又沒什麼錢時，走幾格以內還願意去買
	shopCheck    = 20 * time.Second // 多久想一次要不要買東西
	shopEvery    = 2 * time.Minute  // 逛完一家之後隔多久再逛
	farShopEvery = 30 * time.Minute // 多久才會再為了裝備跑遠
	questEvery   = 5 * time.Minute  // 專程去買想要的裝備，路上被打斷時多久再出發
	farShopLevel = 10               // 幾級以後才為了裝備跑遠
	retryEvery   = 10 * time.Minute // 穿不上的裝備隔多久再試
)

// merchant 是一個有固定位置的商人。
type merchant struct {
	nameID string
	place
	shop *data.Shop
}

// ground 是一處會出現怪物的地方。
type ground struct {
	at    point // 範圍的中心
	span  point // 從中心往橫、直各延伸幾格
	mapID int16
	count int32
	foe   *data.NpcTemplate
}

// handbook 是機器人需要的遊戲資料。
type handbook struct {
	items     *data.ItemTable
	skills    *data.SkillTable
	reqs      *data.SpellbookReqTable // 技能書各職業幾級能學
	attacks   []*data.SkillInfo       // 攻擊魔法
	lessons   []*data.SkillInfo       // 值得學的魔法
	merchants []merchant
	wares     []ware // 走得到的商人賣的裝備與技能書
	holds     []*stronghold
	bulwarks  map[place]*bulwark // 城門的位置 → 城門
	doors     *data.DoorTable
	seams     map[int16]map[point][]*bulwark // 地圖 → 城門兩邊的格子 → 城門；找路時每一格都要查，先分地圖比較快
	cracks    map[int16]map[point]bool       // 地圖 → 城堡裡只有一格寬的縫
	crownGfx  uint16                         // 皇冠的外型
	grounds   []ground
	spots     []spot
	spotAt    map[place]int // 一區的左上角 → 在 spots 的位置
	gates     []gate
	gatesOn   map[int16][]int          // 地圖 → 從那裡出發的門在 gates 的位置
	entered   map[int16]bool           // 有門可以從別的地圖進去的地圖
	portals   map[int16]map[point]bool // 踩上去就會被送走的格子
	odd       map[int16]*sieve         // 地圖 → portals、seams、cracks 的格子，見 flag
	drops     *data.DropTable
	tricks    *data.MobSkillTable // 怪物的技能
	towns     []town
	mapNames  map[int16]string
	foeNames  map[string][]*data.NpcTemplate // 名稱 → 怪物，同名的可能有好幾種
	itemNames map[string]*data.ItemInfo
	spells    map[string]*data.SkillInfo    // 名稱 → 值得學的魔法
	areas     map[string]place              // 地名 → 進去之後站的地方
	services  map[string][]place            // 設施的種類 → 在哪些地方
	helpers   map[int32][]stand             // NPC 編號 → 會免費幫忙的 NPC 站的地方
	dummies   []place                       // 木人
	dummyGfx  map[uint16]bool               // 木人的外型
	sources   map[int32][]*data.NpcTemplate // 道具編號 → 會掉的怪物
	price     map[int32]int32               // 道具編號 → 商店用多少錢收購
	pawn      []map[int32]int32             // 第幾個基地 → 道具編號 → 那個村莊用多少錢收購
	coins     map[int32]float64             // 怪物編號 → 穩定掉落（不算稀有的）平均值多少錢
	loot      map[int32]float64             // 怪物編號 → 平均掉多少錢（道具用商店收購價計算）
	foes      map[foeKey]*data.NpcTemplate
	mimics    []*data.NpcTemplate // 會變成玩家樣子的怪物
	stuff     map[int32]bool      // 有人收的材料，見 companion_pool.go
	relics    map[int32]relic     // 不能交易的任務道具
	boxes     map[int32]bool      // 工匠給的袋子
	artisans  []artisan           // 見 companion_craft.go
	crafts    []int32             // 找工匠做得出來、任何人都能拿的裝備
}

// foeKey 是畫面上看得出怪物種類的特徵。同名同外型的怪物在不同地圖可能習性不同，
// 所以先連地圖一起比對；anyMap 與 level 0 代表不看地圖、不看等級。
type foeKey struct {
	nameID string
	gfx    uint16
	mapID  int16
	level  byte
}

const anyMap = -1

// foe 找出畫面上的怪物是哪一種，找不到時回傳 nil。
func (h *handbook) foe(name string, gfx uint16, mapID int16, level byte) *data.NpcTemplate {
	if h == nil {
		return nil
	}
	name, _, _ = strings.Cut(name, "#")
	return cmp.Or(h.foes[foeKey{name, gfx, mapID, level}], h.foes[foeKey{name, gfx, mapID, 0}], h.foes[foeKey{name, gfx, anyMap, level}])
}

// mimic 找出變成玩家樣子的怪物是哪一種：名稱與外型都換掉了，只有等級與經驗值還看得出來。
func (h *handbook) mimic(level byte, exp int32) *data.NpcTemplate {
	if h == nil {
		return nil
	}
	i := slices.IndexFunc(h.mimics, func(t *data.NpcTemplate) bool { return t.Level == int16(level) && t.Exp == exp })
	if i < 0 {
		return nil
	}
	return h.mimics[i]
}

// addFoe 登記一種怪物；特徵相同時留下會主動攻擊的，寧可小心一點。
func (h *handbook) addFoe(npc *data.NpcTemplate, mapID int16) {
	name, gfx, level := npc.NameID, uint16(npc.GfxID), byte(min(npc.Level, 255))
	if npc.Doppel && !slices.Contains(h.mimics, npc) {
		h.mimics = append(h.mimics, npc)
	}
	for _, key := range []foeKey{{name, gfx, mapID, level}, {name, gfx, mapID, 0}, {name, gfx, anyMap, level}} {
		if old := h.foes[key]; old == nil || npc.Agro && !old.Agro {
			h.foes[key] = npc
		}
	}
}

// addPack 登記一隻怪物和牠帶的隨從，以及倒下後會變成的怪物。
func (h *handbook) addPack(npcs *data.NpcTable, gangs *data.MobGroupTable, npcID, groupID int32, mapID int16) {
	ids := []int32{npcID}
	if gang := gangs.Get(groupID); gang != nil {
		for _, m := range gang.Minions {
			ids = append(ids, m.NpcID)
		}
	}
	for _, id := range ids {
		for npc := npcs.Get(id); npc != nil && npc.Impl == "L1Monster" && npc.Level > 0; npc = npcs.Get(npc.TransformID) {
			h.addFoe(npc, mapID)
		}
	}
}

// loadYAML 讀取一份 YAML 檔。
func loadYAML(path string, into any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("載入 %s: %w", path, err)
	}
	if err := yaml.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("解析 %s: %w", path, err)
	}
	return nil
}

// loadHandbook 讀取道具、魔法與商人的資料。
func loadHandbook() (*handbook, error) {
	items, err := data.LoadItemTable("data/yaml/weapon_list.yaml", "data/yaml/armor_list.yaml", "data/yaml/etcitem_list.yaml")
	if err != nil {
		return nil, fmt.Errorf("載入道具: %w", err)
	}
	skills, err := data.LoadSkillTable("data/yaml/skill_list.yaml")
	if err != nil {
		return nil, fmt.Errorf("載入魔法: %w", err)
	}
	reqs, err := data.LoadSpellbookReqTable("data/yaml/spellbook_level_req.yaml")
	if err != nil {
		return nil, fmt.Errorf("載入技能書: %w", err)
	}
	shops, err := data.LoadShopTable("data/yaml/shop_list.yaml")
	if err != nil {
		return nil, fmt.Errorf("載入商店: %w", err)
	}
	npcs, err := data.LoadNpcTable("data/yaml/npc_list.yaml")
	if err != nil {
		return nil, fmt.Errorf("載入 NPC: %w", err)
	}
	var spawns []data.SpawnEntry
	for _, path := range []string{"data/yaml/spawn_list.yaml", "data/yaml/spawn_supplement.yaml"} { // 伺服器也是兩份都讀；少讀一份，裡面的怪物就估不出危險
		more, err := data.LoadSpawnList(path)
		if err != nil {
			return nil, err
		}
		spawns = append(spawns, more...)
	}
	var travel struct {
		Teleports []data.TeleportDest `yaml:"teleports"`
	}
	if err := loadYAML("data/yaml/teleport_list.yaml", &travel); err != nil {
		return nil, err
	}
	var portals []data.PortalEntry
	if err := loadYAML("data/yaml/portal_list.yaml", &portals); err != nil {
		return nil, err
	}
	var towns struct {
		Towns []town `yaml:"towns"`
	}
	if err := loadYAML("data/yaml/town_list.yaml", &towns); err != nil {
		return nil, err
	}
	var maps struct {
		Maps []data.MapInfo `yaml:"maps"`
	}
	if err := loadYAML("data/yaml/map_list.yaml", &maps); err != nil {
		return nil, err
	}
	drops, err := data.LoadDropTable("data/yaml/drop_list.yaml")
	if err != nil {
		return nil, fmt.Errorf("載入掉落: %w", err)
	}
	tricks, err := data.LoadMobSkillTable("data/yaml/mob_skill_list.yaml")
	if err != nil {
		return nil, fmt.Errorf("載入怪物技能: %w", err)
	}
	bosses, err := data.LoadBossSpawnTable("data/yaml/boss_spawn.yaml", time.Now())
	if err != nil {
		return nil, fmt.Errorf("載入頭目: %w", err)
	}
	nightly, err := data.LoadTimeSpawns("data/yaml/time_spawn.yaml")
	if err != nil {
		return nil, fmt.Errorf("載入夜晚的怪物: %w", err)
	}
	gangs, err := data.LoadMobGroupTable("data/yaml/mobgroup_list.yaml")
	if err != nil {
		return nil, fmt.Errorf("載入怪物群體: %w", err)
	}
	doors, err := data.LoadDoorTable("data/yaml/door_gfx.yaml", "data/yaml/door_spawn.yaml")
	if err != nil {
		return nil, fmt.Errorf("載入門: %w", err)
	}
	doormen := map[int32]bool{}
	for _, d := range doors.Spawns() {
		doormen[d.Keeper] = true
	}
	book := &handbook{
		doors: doors,
		items: items, skills: skills, reqs: reqs, drops: drops, tricks: tricks, towns: towns.Towns,
		mapNames: map[int16]string{}, loot: map[int32]float64{}, gatesOn: map[int16][]int{}, entered: map[int16]bool{}, foes: map[foeKey]*data.NpcTemplate{},
		helpers: map[int32][]stand{}, dummyGfx: map[uint16]bool{}, services: map[string][]place{},
	}
	for _, m := range maps.Maps {
		book.mapNames[m.MapID] = strings.Trim(m.Name, " '\"")
	}
	book.addPortals(portals)
	for _, s := range skills.All() {
		if !learnable(s) {
			continue
		}
		if attackSpell(s) || s.SkillID == turnUndeadID {
			book.attacks = append(book.attacks, s)
		}
		if useful(s) {
			book.lessons = append(book.lessons, s)
		}
	}
	stands := map[int32][]gate{} // 傳送師站的地方
	for _, s := range spawns {
		shop, npc := shops.Get(s.NpcID), npcs.Get(s.NpcID)
		if npc == nil {
			continue
		}
		if npc.Impl == "L1Teleporter" {
			stands[s.NpcID] = append(stands[s.NpcID], gate{keeper: npc.Name, nameID: npc.NameID, at: point{s.X, s.Y}, mapID: s.MapID})
		}
		if npc.Impl == "L1Scarecrow" {
			book.dummies = append(book.dummies, place{s.MapID, point{s.X, s.Y}})
			book.dummyGfx[uint16(npc.GfxID)] = true
		}
		if npc.Impl == "L1Dwarf" {
			book.helpers[vaultKeeper] = append(book.helpers[vaultKeeper], stand{npc.NameID, place{s.MapID, point{s.X, s.Y}}})
		}
		if slices.Contains(helperNPCs, s.NpcID) || s.NpcID == lyraNPC || slices.Contains(confessors, s.NpcID) || castleStaff(s.NpcID) || doormen[s.NpcID] || isArtisan(s.NpcID) {
			book.helpers[s.NpcID] = append(book.helpers[s.NpcID], stand{npc.NameID, place{s.MapID, point{s.X, s.Y}}})
		}
		if npc.Impl == "L1Monster" && npc.Level > 0 {
			book.addFoe(npc, s.MapID)
			at, span, count := point{s.X, s.Y}, point{}, int32(s.Count)
			if s.LocX1 > 0 && s.LocX2 > 0 { // 在一塊範圍內出現
				at = point{(s.LocX1 + s.LocX2) / 2, (s.LocY1 + s.LocY2) / 2}
				span = point{max(s.LocX2-s.LocX1, 0) / 2, max(s.LocY2-s.LocY1, 0) / 2}
			} else if s.RandomX > 0 || s.RandomY > 0 {
				span = point{s.RandomX, s.RandomY}
			} else if count > 1 { // 沒寫範圍的散在附近，和伺服器的規則一樣
				radius := min(count*6, 30)
				span = point{radius, radius}
			}
			book.grounds = append(book.grounds, ground{at, span, s.MapID, max(count, 1), npc})
		}
		// 「古代」商人是測試用的 1 金幣商店，機器人不去那裡買
		if strings.HasPrefix(npc.Name, "古代") {
			continue
		}
		book.register(npc, shop, place{s.MapID, point{s.X, s.Y}})
		if shop == nil {
			continue
		}
		book.merchants = append(book.merchants, merchant{npc.NameID, place{s.MapID, point{s.X, s.Y}}, shop})
	}
	for _, s := range bosses.Spawns { // 頭目只要認得就好，不當成練功的地方
		for i := range max(s.MapRandom, 1) {
			book.addPack(npcs, gangs, s.NpcID, s.GroupID, s.MapID+int16(i))
		}
	}
	for _, s := range spawns {
		book.addPack(npcs, gangs, s.NpcID, s.MobGroupID, s.MapID)
	}
	for _, s := range nightly { // 晚上才出現，也只要認得
		book.addPack(npcs, gangs, s.NpcID, 0, s.MapID)
	}
	for _, d := range travel.Teleports {
		town := (d.MapID == 0 || d.MapID == 4) && !strings.Contains(d.Action, "elvenforest") && book.village(d.MapID, point{d.X, d.Y}, villageRange)
		town = town || camps[islandCamp].within(d.MapID, point{d.X, d.Y}, villageRange) // 藥水商人在村外
		if !town && d.MapID != valleyCave && d.MapID != silveriaMap && d.MapID != silentMap && d.MapID != cavernMap {
			continue // 只去說話之島與大陸上有補給的村莊、新手村的地監、幻術師與黑暗妖精的村莊、大洞穴；妖精森林只讓妖精住
		}
		for _, g := range stands[d.NpcID] {
			g.action, g.to, g.toMap, g.price = d.Action, point{d.X, d.Y}, d.MapID, d.Price
			book.gates = append(book.gates, g)
		}
	}
	for _, t := range book.towns {
		book.services[villages] = append(book.services[villages], t.place())
	}
	for i, g := range book.gates {
		if at := (place{g.mapID, g.at}); !g.stepped() && !slices.Contains(book.services[teleporters], at) {
			book.services[teleporters] = append(book.services[teleporters], at)
		}
		book.gatesOn[g.mapID] = append(book.gatesOn[g.mapID], i)
		if g.mapID != g.toMap {
			book.entered[g.toMap] = true
		}
	}
	book.spots, book.spotAt = spotsOf(book.grounds, nil)
	book.appraise(npcs)
	if crown := npcs.Get(crownNpcID); crown != nil {
		book.crownGfx = uint16(crown.GfxID)
	}
	book.stockWares()
	book.index()
	return book, book.learnTrades()
}

// appraise 算出每種怪物平均掉多少錢。
func (h *handbook) appraise(npcs *data.NpcTable) {
	h.price, h.pawn, h.coins = map[int32]int32{adenaID: 1}, make([]map[int32]int32, len(camps)), map[int32]float64{}
	for i := range h.pawn {
		h.pawn[i] = map[int32]int32{}
	}
	within := h.connected(rally.mapID)
	for _, home := range camps {
		maps.Copy(within, h.connected(home.mapID))
	}
	for _, m := range h.merchants {
		if !within[m.mapID] {
			continue // 去不了的地方，出價再高也賣不掉
		}
		for _, item := range m.shop.PurchasingItems {
			h.price[item.ItemID] = max(h.price[item.ItemID], item.PurchasingPrice)
			for i, home := range camps {
				if home.within(m.mapID, m.at, 2*townNear) {
					h.pawn[i][item.ItemID] = max(h.pawn[i][item.ItemID], item.PurchasingPrice)
				}
			}
		}
	}
	for _, g := range h.grounds {
		if _, done := h.loot[g.foe.NpcID]; done {
			continue
		}
		total := 0.0
		for _, d := range h.drops.Get(g.foe.NpcID) {
			worth := float64(d.Chance) / 1e6 * float64(d.Min+max(d.Max, d.Min)) / 2 * float64(h.price[d.ItemID])
			total += worth
			if d.Chance >= steadyDrop {
				h.coins[g.foe.NpcID] += worth
			}
		}
		h.loot[g.foe.NpcID] = total
	}
}

// connected 是從 mapID 出發，沿著門與傳送師到得了的所有地圖。
func (h *handbook) connected(mapID int16) map[int16]bool {
	seen, queue := map[int16]bool{mapID: true}, []int16{mapID}
	for len(queue) > 0 {
		from := queue[0]
		queue = queue[1:]
		for _, i := range h.gatesOn[from] {
			if to := h.gates[i].toMap; !seen[to] {
				seen[to] = true
				queue = append(queue, to)
			}
		}
	}
	return seen
}

// village 判斷 reach 格內有沒有賣治癒藥水的商人。
func (h *handbook) village(mapID int16, at point, reach int32) bool {
	return slices.ContainsFunc(h.merchants, func(m merchant) bool {
		return m.mapID == mapID && m.at.distance(at) <= reach && sells(m.shop, healPotionID)
	})
}

func sells(shop *data.Shop, itemID int32) bool {
	return slices.ContainsFunc(shop.SellingItems, func(item *data.ShopItem) bool { return item.ItemID == itemID })
}

// identify 由背包顯示的名稱、圖示與祝福狀態找出是哪一種道具，找不到時回傳 nil。
func (h *handbook) identify(name string, gfx uint16, bless byte) *data.ItemInfo {
	if h == nil {
		return nil
	}
	name, _, _ = strings.Cut(name, " (")
	name, _, _ = strings.Cut(name, " [")
	if info := h.named(name, gfx, bless); info != nil {
		return info // 有些名稱本身就以「+9」開頭，例如「+9 萬聖節龍盔甲」，要先整個比對
	}
	_, name = splitEnchant(name)
	return h.named(name, gfx, bless)
}

// named 找出名稱、圖示與祝福狀態都符合的道具。
func (h *handbook) named(name string, gfx uint16, bless byte) *data.ItemInfo {
	const sealed = 128
	var found *data.ItemInfo // 還沒鑑定時不知道是不是祝福的，當成普通的
	for _, info := range h.items.FindByName(name) {
		if info.Name != name || uint16(info.InvGfx) != gfx {
			continue
		}
		if info.ItemID == oldValleyScrollID {
			return h.items.Get(valleyScrollID)
		}
		if int(info.Bless) == int(bless%sealed) {
			return info
		}
		if found == nil {
			found = info
		}
	}
	return found
}

// enchantOf 是畫面上這個名稱代表強化了幾級；名稱本身的「+9」不算。
func enchantOf(name string, info *data.ItemInfo) int {
	if info != nil {
		if own, _ := splitEnchant(info.Name); own != 0 && strings.HasPrefix(name, info.Name) {
			return 0
		}
	}
	level, _ := splitEnchant(name)
	return level
}

// splitEnchant 拆開「+3 長劍」；沒有強化時等級是 0。
func splitEnchant(name string) (level int, rest string) {
	head, tail, ok := strings.Cut(name, " ")
	if !ok || head == "" || (head[0] != '+' && head[0] != '-') {
		return 0, name
	}
	n, err := strconv.Atoi(head)
	if err != nil {
		return 0, name
	}
	return n, tail
}

// classesOf 依職業編號列出誰能用這件裝備；全部都是 false 代表沒有限制。
func classesOf(info *data.ItemInfo) [7]bool {
	return [...]bool{info.UseRoyal, info.UseKnight, info.UseElf, info.UseMage, info.UseDarkElf, info.UseDragonKnight, info.UseIllusionist}
}

// usable 判斷職業與等級能不能用這件裝備。受詛咒的裝備脫不下來，不穿。
func usable(info *data.ItemInfo, class int, level byte) bool {
	const cursed = 2
	if info.Category == data.CategoryEtcItem || info.Bless == cursed || forbidden(info) ||
		(info.MinLevel > 0 && int(level) < info.MinLevel) || (info.MaxLevel > 0 && int(level) > info.MaxLevel) {
		return false
	}
	if allowed := classesOf(info); !allowed[class] && slices.Contains(allowed[:], true) {
		return false
	}
	if info.Category == data.CategoryArmor {
		return world.ArmorSlotFromType(info.Type) != world.SlotNone
	}
	switch info.Type {
	case "bow":
		return class == classElf // 別的職業不會去補箭
	case "singlebow", "gauntlet", "arrow", "sting":
		return false
	case "claw", "edoryu":
		return class == classDarkElf
	}
	return true
}

const (
	classDarkElf      = 4
	classDragonKnight = 5
)

// perks 是裝備附加的能力值合計。
func perks(info *data.ItemInfo) int {
	return info.AddStr + info.AddDex + info.AddCon + info.AddInt + info.AddWis + 2*info.AddSP + info.AddHP/10 + info.AddMP/10
}

// score 估計一件裝備的價值，只用來和同部位的比較。
func score(info *data.ItemInfo, enchant int) int {
	extra := perks(info)
	if info.Category == data.CategoryWeapon {
		return (info.DmgSmall+info.DmgLarge)/2 + 2*info.DmgMod + info.HitMod + 2*enchant + info.MagicDmgMod + 2*extra
	}
	return 2*(max(info.AC, -info.AC)+enchant+info.DmgReduction) + info.MDef/4 + extra
}

// arrows 是剩下的箭。
func (b *companion) arrows() int32 {
	total := int32(0)
	for _, it := range b.bag {
		if it.info != nil && it.info.ItemType == "arrow" {
			total += it.count
		}
	}
	return total
}

func (b *companion) holdsBow() bool {
	i := b.wearing(world.SlotWeapon)
	return i >= 0 && b.bag[i].info.Type == "bow"
}

func (b *companion) outOfArrows() bool { return b.holdsBow() && b.arrows() == 0 }

// ownsBow 判斷有沒有用得了的弓，沒箭時收在背包裡也算。
func (b *companion) ownsBow() bool {
	return slices.ContainsFunc(b.bag, func(it bagItem) bool {
		return it.info != nil && it.info.Type == "bow" && usable(it.info, b.class, b.level)
	})
}

// slotOf 是裝備的部位；武器固定是 SlotWeapon。
func slotOf(info *data.ItemInfo) world.EquipSlot {
	if info.Category == data.CategoryWeapon {
		return world.SlotWeapon
	}
	return world.ArmorSlotFromType(info.Type)
}

// wear 換上背包裡更好的裝備。內衣要在盔甲與斗篷之前穿，外層擋住時先脫外層。
func (b *companion) wear(now time.Time) *packet.Writer {
	if b.purging() {
		return nil
	}
	best, bestGain := -1, 0
	layer := func(i int) int {
		switch slotOf(b.bag[i].info) {
		case world.SlotTShirt:
			return 2
		case world.SlotArmor:
			return 1
		}
		return 0
	}
	for i, it := range b.bag {
		if it.equipped || now.Before(b.tried[it.id]) || b.banned(it) {
			continue
		}
		g := b.gain(it.info, it.enchant)
		if g > 0 && (best < 0 || layer(i) > layer(best) || layer(i) == layer(best) && g > bestGain) {
			best, bestGain = i, g
		}
	}
	if best < 0 {
		return nil
	}
	for _, slot := range []world.EquipSlot{world.SlotCloak, world.SlotArmor} {
		outer := layer(best) == 2 || layer(best) == 1 && slot == world.SlotCloak
		if i := b.wearing(slot); outer && i >= 0 {
			if now.Before(b.tried[b.bag[i].id]) {
				return nil // 才剛脫過還穿著，可能脫不下來
			}
			b.tried[b.bag[i].id] = now.Add(5 * time.Second)
			return useItem(b.bag[i].id)
		}
	}
	if pkt := b.appraise(best, now); pkt != nil {
		return pkt
	}
	b.tried[b.bag[best].id] = now.Add(retryEvery)
	return useItem(b.bag[best].id)
}

// wearing 回傳某個部位穿著的道具在背包的位置，沒有時是 -1。
func (b *companion) wearing(slot world.EquipSlot) int {
	return slices.IndexFunc(b.bag, func(it bagItem) bool { return it.equipped && it.info != nil && slotOf(it.info) == slot })
}

// enchant 用強化卷軸強化身上的裝備，只到安全值為止，不會爆掉。
func (b *companion) enchant(now time.Time) *packet.Writer {
	if now.Before(b.nextEnchant) {
		return nil
	}
	b.nextEnchant = now.Add(3 * time.Second)
	apply := func(scroll bagItem, id int32, info *data.ItemInfo, enchant int) *packet.Writer {
		if b.provident() {
			fmt.Printf("✦ %s（%d 級）強化 %s（原本 +%d）\n", b.charName, b.level, info.Name, enchant)
		}
		w := useItem(scroll.id)
		w.WriteD(id)
		return w
	}
	for _, scroll := range b.bag {
		kind := scroll.kind()
		if _, ivory := ivoryScrolls[kind]; ivory {
			if p := b.temper(kind); p.id != 0 {
				return apply(scroll, p.id, p.info, p.enchant)
			}
			continue
		}
		if !enchants(kind) || kind == scroll.info.ItemID && b.useless(scroll) {
			continue // 要賣掉換錢的；祝福的沒有人收，自己用
		}
		if target, ok := b.enchantTarget(kind); ok {
			return apply(scroll, target.id, target.info, target.enchant)
		}
	}
	return nil
}

// itemName 是背包裡這一疊東西的名稱。
func (b *companion) itemName(id int32) string {
	for _, it := range b.bag {
		if it.id == id && it.info != nil {
			return it.info.Name
		}
	}
	return "東西"
}

// stack 是背包裡這一疊還有幾個，不在了就是 0。
func (b *companion) stack(id int32) int32 {
	for _, it := range b.bag {
		if it.id == id {
			return max(it.count, 1)
		}
	}
	return 0
}

// count 是背包裡某種道具的數量。
func (b *companion) count(itemID int32) int32 {
	total := int32(0)
	for _, it := range b.bag {
		if it.info != nil && it.kind() == itemID {
			total += it.count
		}
	}
	return total
}

// afford 判斷買完之後還留有 keep 分之一以上的錢；稅率不知道，先多算三成。要買魔法袋的錢另外留著。
func (b *companion) afford(price int64, keep int64) bool {
	if b.founding() { // 先存錢創立血盟
		return false
	}
	gold := int64(b.count(adenaID))
	if b.saving() {
		gold -= potionBagGold
	}
	return gold > 0 && price*13/10 <= gold-gold/keep
}

// vital 是沒有就不能練功的東西，存錢時也要買。
func vital(itemID int32) bool {
	return itemID == healPotionID || itemID == arrowID || itemID == homeScrollID || itemID == clanScrollID || itemID == meatID
}

// deal 決定在這家店要做的下一筆買賣，沒有時回傳 nil。
func (b *companion) deal(shop *data.Shop, npc int32) *packet.Writer {
	if w := b.sellSpare(shop, npc); w != nil {
		return w
	}
	if b.islanded() || b.penned() { // 該離開說話之島或歐姆地監了，錢全部留著付船資與傳送費；以前一有零錢就買肉，永遠湊不到五十元
		return nil
	}
	refused := func(itemID int32) bool { return npc != 0 && slices.Contains(b.bids, b.bidOn(itemID)) }
	order := func(i int, n int32) *packet.Writer {
		if npc != 0 {
			b.bids = append(b.bids, b.bidOn(shop.SellingItems[i].ItemID))
		}
		return buy(npc, i, n)
	}
	best, bestGain := -1, 0
	for i, item := range shop.SellingItems {
		info := b.crew.book.items.Get(item.ItemID)
		if g := b.merit(info); g > bestGain && b.sensible(info, item.SellingPrice) && !refused(item.ItemID) {
			best, bestGain = i, g
		}
	}
	if bestGain >= worthAll {
		return order(best, 1)
	}
	if i := slices.IndexFunc(shop.SellingItems, func(it *data.ShopItem) bool { return it.ItemID == homeScrollID }); i >= 0 && b.bare() && !refused(homeScrollID) {
		for n := b.wanted(homeScrollID, shop); n > 0; n /= 2 { // 保命的先買，水可以少買幾瓶
			if int64(shop.SellingItems[i].SellingPrice)*int64(n)*13/10 <= int64(b.count(adenaID)) {
				return order(i, n)
			}
		}
	}
	for i, item := range shop.SellingItems {
		if refused(item.ItemID) {
			continue // 一直重試會用完這一趟的次數，輪不到後面的東西
		}
		pack := max(item.PackCount, 1) // 箭是一次賣好幾支
		for n := (b.wanted(item.ItemID, shop) + pack - 1) / pack; n > 0; n /= 2 {
			cost := int64(item.SellingPrice) * int64(n)
			if b.afford(cost, 3) || (vital(item.ItemID) && (b.saving() || b.founding())) && cost*13/10 <= int64(b.count(adenaID)) {
				return order(i, n)
			}
		}
	}
	if best >= 0 {
		return order(best, 1)
	}
	return nil
}

// bid 是向商人買的東西，和開口時身上有幾個。同一趟再想買時數量還是一樣，就是伺服器不賣：背不動、背包滿了或錢不夠付稅。
type bid struct{ itemID, had int32 }

func (b *companion) bidOn(itemID int32) bid { return bid{itemID, b.count(itemID)} }

// wanted 是還缺幾個補給品。
func (b *companion) wanted(itemID int32, shop *data.Shop) int32 {
	gold, water := b.count(adenaID), b.potions()
	thirsty := water < b.thirstyBelow() && b.canCarry() >= fewWater && !b.islanded()          // 該離開說話之島的，錢留著付傳送費
	strong := b.maxHP >= 150 && gold >= 15000 && !b.founding() && sells(shop, strongPotionID) // 血多時小瓶的補不夠快
	missing := func(low, full int32) int32 {
		if n := b.count(itemID); n < low {
			return full - n
		}
		return 0
	}
	if e := b.errand; e.buy && e.item == itemID {
		return max(e.count-b.count(itemID), 0) // 主人託買的
	}
	switch {
	case itemID == meatID && b.hungry():
		return b.appetite(b.crew.book.items.Get(meatID))
	case itemID == healPotionID && thirsty && b.saving():
		if name, _, _ := b.crew.nextBuyer(b.camp, time.Now()); name == b.charName {
			return 0 // 隊友正在湊錢給自己，馬上就有一整袋
		}
		return min(savingWater-water, b.canCarry())
	case itemID == healPotionID && thirsty && !strong, itemID == strongPotionID && thirsty && strong:
		full := b.stockUpTo()
		if strong {
			full = min(full, stockFull) // 一瓶補得多，不用帶那麼多
		}
		return min(full-water, b.canCarry())
	case itemID == clanScrollID && b.wantsAudit(time.Now()):
		return missing(1, 1)
	case itemID == clanScrollID && b.level >= siegeLevel && b.bracing(time.Now()): // 趕回去守城
		return missing(1, 2)
	case itemID == homeScrollID && gold >= scrollRich: // 血快沒了、水喝完了都靠它回村；一張一百多元，比倒下一次便宜得多
		return missing(2, 4)
	case itemID == homeScrollID && b.squadding() && gold >= scrollGold && b.count(ivoryHomeID) == 0: // 走散了也要靠它回村，而且只要一個人沒有，整隊就得用走的
		if gold < scrollPair {
			return missing(1, 1)
		}
		return missing(1, 2)
	case itemID == uncurseID && b.hexed():
		return missing(1, 1)
	case itemID == appraiseID && b.squadding() && gold >= appraiseGold && b.count(identifyID) == 0:
		return missing(1, 2)
	case itemID == teleportScrollID && gold >= 3000 && b.level >= leaveLevel && !b.squadding():
		return missing(2, 5)
	case itemID == hastePotionID && b.squadding() && b.potions() >= potionsLow && gold >= 1200:
		return missing(1, min(2+gold/2500, bravesMost)) // 走路和攻擊都快三成，換到的比花掉的多；一瓶和一瓶水一樣重，有錢也不要多帶
	case itemID == hastePotionID && gold >= 12000:
		return missing(1, 3)
	case (itemID == bravePotionID || itemID == lifeFruitID) && b.desire.item != 0 && sells(shop, b.desire.item): // 先買存了很久的錢要買的東西
		return 0
	case itemID == bravePotionID && gold >= 10000 && b.class == classKnight: // 五分鐘八百元，打怪與走路都快三成
		return missing(2, min(2+gold/5000, bravesMost))
	case itemID == lifeFruitID && gold >= 5000 && (b.class == classDragonKnight || b.class == classIllusionist): // 八分鐘五百元
		return missing(2, min(2+gold/2500, bravesMost))
	case itemID == arrowID && b.class == classElf && b.arrows() < 100 && gold >= 2000:
		return arrowsMost // 十支才一元，也很輕；射完了又得跑一趟
	case itemID == arrowID && b.class == classElf && b.arrows() < 100:
		return 300
	case itemID == silverArrowID && gold >= 2000 && b.ownsBow():
		return missing(silverLow, silverMost)
	case itemID == curePotionID && gold >= 8000 && b.level >= farShopLevel && b.bestCure() == nil:
		return missing(1, 3)
	}
	return 0
}

func (b *companion) owns(info *data.ItemInfo) bool {
	return slices.ContainsFunc(b.bag, func(it bagItem) bool { return it.info == info })
}

func buy(npc int32, index int, count int32) *packet.Writer {
	return dealPacket(npc, 0, int32(index), count)
}

// dealPacket 組出一筆買賣；kind 0 是買（which 是商品順序）、1 是賣（which 是道具編號）。
func dealPacket(npc int32, kind byte, which, count int32) *packet.Writer {
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_BUY_SELL)
	w.WriteD(npc)
	w.WriteC(kind)
	w.WriteH(1)
	w.WriteD(which)
	w.WriteD(count)
	return w
}

// sellSpare 賣掉用不到的東西。強化過的與主人給的留著。
func (b *companion) sellSpare(shop *data.Shop, npc int32) *packet.Writer {
	for _, it := range b.bag {
		if n := b.excess(it); n > 0 && buys(shop, it.info.ItemID) {
			return dealPacket(npc, 1, it.id, n)
		}
	}
	return nil
}

// planShopping 找最近、現在值得去的店；reach 是平常願意走幾格。
// 缺水時走遠一點也要買到，錢夠買好裝備時偶爾也會跑去別的村莊。
func (b *companion) planShopping(reach int32, now time.Time) (merchant, journey, bool) {
	stroll := float64(reach) * detourRate // 順路就會去的距離
	limit := stroll
	gold := b.count(adenaID)
	thirsty := b.potions() < b.thirstyBelow() && b.canCarry() >= fewWater && gold >= 200 && !b.islanded() && !b.penned()
	parched := thirsty && (!b.teamed() || b.captain != "" && b.potions() == 0) // 有隊伍時等隊長帶大家一起回村買水，喝完了就自己去
	treasure := b.treasure(now)
	if thirsty || b.hp*10 < b.maxHP*8 { // 別的村莊外面怪物很強，先買水、把血補回來再去
		treasure = 0
	}
	laden := b.laden()
	browse := b.level >= farShopLevel && now.After(b.nextFarShop)
	quest := !thirsty && b.ready() && (now.After(b.nextQuest) || b.merit(b.crew.book.items.Get(b.desire.item)) >= worthAll) // 想要的東西錢存夠了，再遠也去買
	unarmed := b.class == classElf && b.arrows() == 0 && gold >= 200 && b.ownsBow()
	stranded := b.wantsAudit(now) && b.count(clanScrollID) == 0 && gold >= 1000 // 城主該回城了，沒有卷軸回不去
	if b.mode == modeFree && b.level >= leaveLevel && (parched || laden || browse || quest || treasure != 0 || unarmed || stranded) {
		limit = shopFar
	}
	bare := b.bare()
	onFoot := bare && limit < scrollWalk
	if onFoot {
		limit = scrollWalk
	}
	best, bestCost, from, urgent := merchant{}, limit, -1, false
	var reached []arrival
	switch { // 自己去，不帶著隊伍
	case onFoot: // 只差一張卷軸，走過去就好，不要花傳送費去別的村莊
		reached = b.explore(limit, 0, now)
	case limit != stroll && treasure != 0: // 賣掉就有一大筆錢，傳送費花得起
		reached = b.explore(limit, int64(gold)/2, now)
	case limit != stroll && quest:
		reached = b.survey(limit, now)
	default:
		reached = b.outings(limit, now)
	}
	for _, m := range b.crew.book.merchants {
		i, cost := nearest(reached, m.place)
		pays := treasure != 0 && buys(m.shop, treasure) || quest && sells(m.shop, b.desire.item) || unarmed && sells(m.shop, arrowID) || stranded && sells(m.shop, clanScrollID) || bare && sells(m.shop, homeScrollID) && (!thirsty || sells(m.shop, healPotionID))
		first := pays && !thirsty // 快沒水時先買水，不然先去賣值錢的東西
		if i < 0 || cost >= limit || urgent && !first || urgent == first && cost >= bestCost || now.Before(b.noWay[m.place]) || thirsty && !pays && !sells(m.shop, healPotionID) || b.deal(m.shop, 0) == nil {
			continue
		}
		if cost > stroll && (!parched && !laden && !pays && b.bargain(m.shop) < worthTravel || b.hazard(reached, i)+b.perils(m.mapID, reached[i].at, m.at) > mostPeril) {
			continue
		}
		best, bestCost, from, urgent = m, cost, i, first
	}
	if quest && limit != stroll && (from < 0 || !sells(best.shop, b.desire.item) && !urgent) {
		b.giveUp(b.desire.item, now) // 現在去不了
	}
	if treasure != 0 && (from < 0 || bestCost > stroll) {
		b.nextHaul = now.Add(retryEvery) // 去不了或賣不掉時，不要一直跑
	}
	if from < 0 {
		return merchant{}, journey{}, false
	}
	if bestCost > stroll && treasure == 0 && !onFoot { // 剛賣掉值錢的東西時，馬上可以再去買裝備；只是去買卷軸的不算
		b.nextFarShop = now.Add(farShopEvery)
	}
	if quest && sells(best.shop, b.desire.item) {
		b.nextQuest = now.Add(questEvery)
	}
	trip := b.tripFrom(reached, from, bestCost, best.place, dealRange-1, whyShop, now)
	trip.apart, trip.who = bestCost > shopNear || len(trip.legs) > 0, best.nameID // 要搭傳送的自己去就好，不要每個人都付一次錢
	return best, trip, true
}

const (
	silveriaMap = 1000 // 希培莉亞，幻術師的村莊
	silentMap   = 304  // 沉默洞穴，黑暗妖精的村莊；鋼爪只有那裡賣得便宜
)

// bargain 是這家店買得起的裝備裡，最好的一件比現在好多少。
func (b *companion) bargain(shop *data.Shop) int {
	best := 0
	for _, item := range shop.SellingItems {
		if info := b.crew.book.items.Get(item.ItemID); b.sensible(info, item.SellingPrice) {
			best = max(best, b.merit(info))
		}
	}
	return best
}

// shopping 需要時走到商人旁邊，一次做一筆買賣，做完為止；ok 是 false 代表沒有要買東西。
func (b *companion) shopping(now time.Time, reach int32) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.store.shop == nil {
		if b.crew.book == nil || now.Before(b.nextShop) {
			return nil, 0, false
		}
		b.nextShop = now.Add(shopCheck)
		b.aspire(now)
		m, trip, found := b.planShopping(reach, now)
		if !found {
			if pkt := b.waterRun(now); pkt != nil {
				return pkt, 2 * time.Second, true
			}
			return nil, 0, false
		}
		b.store, b.trip, b.dealsLeft, b.bids = m, trip, 12, nil
	}
	arrived := b.mapID == b.store.mapID && b.at.distance(b.whereis(b.store.nameID, b.store.at)) <= dealRange
	switch {
	case b.dealsLeft <= 0:
	case arrived:
		b.trip = journey{}
		pkt, wait, ok = b.trade()
	case b.trip.why == whyShop:
		pkt, wait, ok = b.travel(now)
	}
	if !ok {
		rest := shopEvery
		switch {
		case b.dealsLeft <= 0:
		case !arrived:
			rest = shopCheck / 4 // 路上被別的事打斷，還沒買到
		case b.npcNear(b.store.nameID) == 0: // 應該在這裡卻沒看到，換別家
			b.noWay[b.store.place], rest = now.Add(noWayFor), shopCheck/4
		}
		b.store, b.nextShop = merchant{}, now.Add(rest)
		if b.trip.why == whyShop {
			b.trip = journey{}
		}
	}
	return pkt, wait, ok
}

// waterRun 讓快沒水、又沒有安全的路去買的人，用卷軸回最近的村莊；用不到時是 nil。
// 以前只有會送回自己的基地才用：有人錢夠、也有卷軸，卻因為每條路都要經過打不贏的怪物，一直沒水練了四十幾分鐘。
func (b *companion) waterRun(now time.Time) *packet.Writer {
	if b.mode != modeFree || b.offDuty || b.sieging || !b.squadding() || b.teamed() || b.level < leaveLevel || b.potions() > fewWater || b.canCarry() < fewWater ||
		b.count(adenaID) < stockGold || b.islanded() || b.penned() || len(b.attackers(now)) > 0 {
		return nil
	}
	town := b.nearestTown()
	if !slices.ContainsFunc(b.crew.book.merchants, func(m merchant) bool { return town.within(m.mapID, m.at, 2*townNear) && sells(m.shop, healPotionID) }) { // 肯特的商人離落點 68 格
		return nil
	}
	pkt := b.vaultScroll(town, now)
	if pkt != nil {
		b.nextShop = time.Time{} // 到了馬上去買
	}
	return pkt
}

// trade 和旁邊的商人做下一筆買賣。
func (b *companion) trade() (pkt *packet.Writer, wait time.Duration, ok bool) {
	if id := b.npcNear(b.store.nameID); id != 0 {
		if w := b.deal(b.store.shop, id); w != nil {
			b.dealsLeft--
			return w, jitter(1500 * time.Millisecond), true
		}
	}
	return nil, 0, false
}
