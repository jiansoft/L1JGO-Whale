package main

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/skillcalc"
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

	potionsLow  = 5   // 少於幾瓶就去補
	potionsFull = 20  // 補到幾瓶
	heavyLoad   = 110 // 負重（滿載 242）超過這個值就不再買水

	dealRange  = 4                // 離商人幾格內買賣，伺服器允許 5 格
	shopRange  = 40               // 找路的範圍
	shopCheck  = 20 * time.Second // 多久想一次要不要買東西
	shopEvery  = 2 * time.Minute  // 逛完一家之後隔多久再逛
	retryEvery = 10 * time.Minute // 穿不上的裝備隔多久再試
)

// merchant 是一個有固定位置的商人。
type merchant struct {
	nameID string
	at     point
	mapID  int16
	shop   *data.Shop
}

// ground 是一處會出現怪物的地方。
type ground struct {
	at    point
	mapID int16
	level byte
}

// handbook 是機器人需要的遊戲資料。
type handbook struct {
	items     *data.ItemTable
	skills    *data.SkillTable
	merchants []merchant
	grounds   []ground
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
	shops, err := data.LoadShopTable("data/yaml/shop_list.yaml")
	if err != nil {
		return nil, fmt.Errorf("載入商店: %w", err)
	}
	npcs, err := data.LoadNpcTable("data/yaml/npc_list.yaml")
	if err != nil {
		return nil, fmt.Errorf("載入 NPC: %w", err)
	}
	raw, err := os.ReadFile("data/yaml/spawn_list.yaml")
	if err != nil {
		return nil, fmt.Errorf("載入重生點: %w", err)
	}
	var spawns struct {
		Spawns []struct {
			NpcID int32 `yaml:"npc_id"`
			MapID int16 `yaml:"map_id"`
			X     int32 `yaml:"x"`
			Y     int32 `yaml:"y"`
			X1    int32 `yaml:"locx1"`
			Y1    int32 `yaml:"locy1"`
			X2    int32 `yaml:"locx2"`
			Y2    int32 `yaml:"locy2"`
		} `yaml:"spawns"`
	}
	if err := yaml.Unmarshal(raw, &spawns); err != nil {
		return nil, fmt.Errorf("解析重生點: %w", err)
	}
	book := &handbook{items: items, skills: skills}
	for _, s := range spawns.Spawns {
		shop, npc := shops.Get(s.NpcID), npcs.Get(s.NpcID)
		if npc != nil && npc.Impl == "L1Monster" && npc.Level > 0 {
			at := point{s.X, s.Y}
			if s.X1 > 0 && s.X2 > 0 { // 在一塊範圍內出現
				at = point{(s.X1 + s.X2) / 2, (s.Y1 + s.Y2) / 2}
			}
			book.grounds = append(book.grounds, ground{at, s.MapID, byte(min(npc.Level, 255))})
		}
		// 「古代」商人是測試用的 1 金幣商店，機器人不去那裡買
		if shop == nil || npc == nil || strings.HasPrefix(npc.Name, "古代") {
			continue
		}
		book.merchants = append(book.merchants, merchant{npc.NameID, point{s.X, s.Y}, s.MapID, shop})
	}
	return book, nil
}

// identify 由背包顯示的名稱與圖示找出是哪一種道具，找不到時回傳 nil。
func (h *handbook) identify(name string, gfx uint16) *data.ItemInfo {
	if h == nil {
		return nil
	}
	name, _, _ = strings.Cut(name, " (")
	name, _, _ = strings.Cut(name, " [")
	if _, rest := splitEnchant(name); rest != "" {
		name = rest
	}
	for _, info := range h.items.FindByName(name) {
		if info.Name == name && uint16(info.InvGfx) == gfx {
			return info
		}
	}
	return nil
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

// usable 判斷職業與等級能不能用這件裝備。受詛咒的裝備脫不下來，不穿。
func usable(info *data.ItemInfo, class int, level byte) bool {
	const cursed = 2
	if info.Category == data.CategoryEtcItem || info.Bless == cursed ||
		(info.MinLevel > 0 && int(level) < info.MinLevel) || (info.MaxLevel > 0 && int(level) > info.MaxLevel) {
		return false
	}
	allowed := [...]bool{info.UseRoyal, info.UseKnight, info.UseElf, info.UseMage, info.UseDarkElf, info.UseDragonKnight, info.UseIllusionist}
	if !allowed[class] && slices.Contains(allowed[:], true) {
		return false
	}
	if info.Category == data.CategoryArmor {
		return world.ArmorSlotFromType(info.Type) != world.SlotNone
	}
	switch info.Type {
	case "bow", "singlebow", "gauntlet", "arrow", "sting": // 只會近戰
		return false
	case "claw", "edoryu":
		return class == classDarkElf
	}
	if class == classWizard && info.Type != "staff" {
		return false // 魔杖才有魔法加成
	}
	return !world.IsTwoHanded(info.Type) // 單手武器才能拿盾
}

const classDarkElf = 4

// score 估計一件裝備的價值，只用來和同部位的比較。
func score(info *data.ItemInfo, enchant int) int {
	extra := info.AddStr + info.AddDex + info.AddCon + info.AddInt + info.AddWis + 2*info.AddSP + info.AddHP/10 + info.AddMP/10
	if info.Category == data.CategoryWeapon {
		return (info.DmgSmall+info.DmgLarge)/2 + 2*info.DmgMod + info.HitMod + 2*enchant + info.MagicDmgMod + 2*extra
	}
	return 2*(max(info.AC, -info.AC)+enchant+info.DmgReduction) + info.MDef/4 + extra
}

// slotOf 是裝備的部位；武器固定是 SlotWeapon。
func slotOf(info *data.ItemInfo) world.EquipSlot {
	if info.Category == data.CategoryWeapon {
		return world.SlotWeapon
	}
	return world.ArmorSlotFromType(info.Type)
}

// gain 是換上這件裝備比現在好多少，0 以下代表不用換。
func (b *companion) gain(info *data.ItemInfo, enchant int) int {
	if info == nil || !usable(info, b.class, b.level) {
		return 0
	}
	slot, room := slotOf(info), 1
	if slot == world.SlotRing1 {
		room = 2
	}
	worst, worn, replaceable := 0, 0, false
	for _, it := range b.bag {
		if !it.equipped || it.info == nil {
			continue
		}
		other := slotOf(it.info)
		if slot == world.SlotGuarder && other == world.SlotShield || slot == world.SlotShield && other == world.SlotGuarder {
			return 0 // 盾牌與臂甲只能擇一
		}
		if other != slot {
			continue
		}
		worn++
		if it.gift {
			continue // 主人給的不換掉
		}
		if s := score(it.info, it.enchant); !replaceable || s < worst {
			worst, replaceable = s, true
		}
	}
	switch {
	case worn < room:
		return score(info, enchant)
	case !replaceable:
		return 0
	}
	return score(info, enchant) - worst
}

// wear 換上背包裡更好的裝備。內衣要在盔甲與斗篷之前穿，外層擋住時先脫外層。
func (b *companion) wear(now time.Time) *packet.Writer {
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
		if it.equipped || now.Before(b.tried[it.id]) {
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
	for _, scroll := range b.bag {
		if scroll.info == nil || (scroll.info.ItemID != weaponScrollID && scroll.info.ItemID != armorScrollID) {
			continue
		}
		if target := b.enchantTarget(scroll.info.ItemID); target != 0 {
			w := useItem(scroll.id)
			w.WriteD(target)
			return w
		}
	}
	return nil
}

// enchantTarget 是這種卷軸還能安全強化的一件裝備，沒有時是 0。
func (b *companion) enchantTarget(scrollID int32) int32 {
	for _, it := range b.bag {
		// 象牙塔裝備要用專用的卷軸
		if !it.equipped || it.info == nil || it.enchant >= it.info.SafeEnchant || strings.HasPrefix(it.info.Name, "象牙塔") {
			continue
		}
		if (it.info.Category == data.CategoryWeapon) == (scrollID == weaponScrollID) {
			return it.id
		}
	}
	return 0
}

// count 是背包裡某種道具的數量。
func (b *companion) count(itemID int32) int32 {
	total := int32(0)
	for _, it := range b.bag {
		if it.info != nil && it.info.ItemID == itemID {
			total += it.count
		}
	}
	return total
}

// afford 判斷買完之後還留有 keep 分之一以上的錢；稅率不知道，先多算三成。
func (b *companion) afford(price int64, keep int64) bool {
	gold := int64(b.count(adenaID))
	return price*13/10 <= gold-gold/keep
}

// deal 決定在這家店要做的下一筆買賣，沒有時回傳 nil。
func (b *companion) deal(shop *data.Shop, npc int32) *packet.Writer {
	if w := b.sellSpare(shop, npc); w != nil {
		return w
	}
	potionsWanted := int32(0)
	if b.count(healPotionID) < potionsLow && b.load < heavyLoad {
		potionsWanted = potionsFull - b.count(healPotionID)
	}
	best, bestGain := -1, 0
	for i, item := range shop.SellingItems {
		switch item.ItemID {
		case healPotionID:
			for n := potionsWanted; n > 0; n /= 2 {
				if b.afford(int64(item.SellingPrice)*int64(n), 3) {
					return buy(npc, i, n)
				}
			}
			continue
		case weaponScrollID, armorScrollID:
			if b.count(item.ItemID) == 0 && b.enchantTarget(item.ItemID) != 0 && b.afford(int64(item.SellingPrice), 2) {
				return buy(npc, i, 1)
			}
			continue
		}
		info := b.crew.book.items.Get(item.ItemID)
		if info == nil || !b.afford(int64(item.SellingPrice), 5) || b.owns(info) {
			continue
		}
		if g := b.gain(info, 0); g > bestGain {
			best, bestGain = i, g
		}
	}
	if best >= 0 {
		return buy(npc, best, 1)
	}
	return nil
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

// sellSpare 賣掉用不到的裝備。強化過的與主人給的留著。
func (b *companion) sellSpare(shop *data.Shop, npc int32) *packet.Writer {
	for _, it := range b.bag {
		if it.equipped || it.gift || it.enchant != 0 || it.info == nil || it.info.Category == data.CategoryEtcItem || b.gain(it.info, 0) > 0 {
			continue
		}
		if slices.ContainsFunc(shop.PurchasingItems, func(p *data.ShopItem) bool { return p.ItemID == it.info.ItemID && p.PurchasingPrice > 0 }) {
			return dealPacket(npc, 1, it.id, 1)
		}
	}
	return nil
}

// planShopping 找 reach 格內最近、現在值得去的店。
func (b *companion) planShopping(reach int32) (merchant, bool) {
	best, found := merchant{}, false
	for _, m := range b.crew.book.merchants {
		d := b.at.distance(m.at)
		if m.mapID != b.mapID || d > reach || found && d >= b.at.distance(best.at) {
			continue
		}
		if b.deal(m.shop, 0) != nil {
			best, found = m, true
		}
	}
	return best, found
}

// shopping 需要時走到商人旁邊，一次做一筆買賣，做完為止；ok 是 false 代表沒有要買東西。
func (b *companion) shopping(now time.Time, reach int32) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.store.shop == nil {
		if b.crew.book == nil || now.Before(b.nextShop) {
			return nil, 0, false
		}
		b.nextShop = now.Add(shopCheck)
		m, found := b.planShopping(reach)
		if !found {
			return nil, 0, false
		}
		b.store, b.storeBy, b.dealsLeft = m, now.Add(90*time.Second), 12
	}
	if now.Before(b.storeBy) && b.dealsLeft > 0 {
		if b.at.distance(b.store.at) > dealRange {
			pkt, wait, ok = b.walk(b.store.at, dealRange-1)
		} else {
			pkt, wait, ok = b.trade(now)
		}
	}
	if !ok {
		b.store, b.nextShop = merchant{}, now.Add(shopEvery)
	}
	return pkt, wait, ok
}

// trade 和旁邊的商人做下一筆買賣。
func (b *companion) trade(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	for id, a := range b.actors {
		name, _, _ := strings.Cut(a.name, "#") // 伺服器可以設定在名稱後面加上 NPC 編號
		if a.player || a.monster || name != b.store.nameID || b.at.distance(a.at) > dealRange {
			continue
		}
		if w := b.deal(b.store.shop, id); w != nil {
			b.dealsLeft--
			return w, jitter(1500 * time.Millisecond), true
		}
	}
	return nil, 0, false
}

// ---------- 魔法 ----------

// buffGroups 是會自己施放的輔助魔法。同一組效果會互相取代，後面的比較好，只放學會的最後一個。
var buffGroups = [][]int32{
	{3}, {21}, {8, 12, 48}, {26}, {42}, {43, 54}, {79}, // 法師
	{88},         // 騎士
	{114}, {117}, // 王族
	{99}, {101}, {109}, {110}, // 黑暗妖精
	{181},                      // 龍騎士
	{201}, {206}, {211}, {216}, // 幻術師
}

// itemBuffs 是施放在裝備上的魔法：擬似魔法武器與鎧甲護持。
var itemBuffs = map[int32]world.EquipSlot{12: world.SlotWeapon, 21: world.SlotArmor}

// healSpells 由弱到強。
var healSpells = []int32{1, 19, 35}

const fireWallID = 58 // 要指定地點，不當成一般攻擊魔法

func attackSpell(s *data.SkillInfo) bool {
	const typeAttack = 64
	return s.Type == typeAttack && s.Target == "attack" && s.Area == 0 && s.ItemConsumeID == 0 && s.SkillID != fireWallID && spellDamage(s) > 0
}

func spellDamage(s *data.SkillInfo) int {
	return s.DamageValue + s.DamageDiceCount*(s.DamageDice+1)/2
}

// learnSpells 讀取魔法清單封包：每個位元組是一級，每個位元是該級的一個魔法。
func (b *companion) learnSpells(r *packet.Reader) {
	_ = r.ReadC()
	for level := range b.spells {
		if r.Remaining() == 0 {
			return
		}
		b.spells[level] |= r.ReadC()
	}
}

func (b *companion) knows(s *data.SkillInfo) bool {
	return s != nil && s.SkillLevel >= 1 && s.SkillLevel <= len(b.spells) && b.spells[s.SkillLevel-1]&byte(s.IDBitmask) != 0
}

// study 買下一個魔法；學魔法不用走到商人旁邊。
func (b *companion) study(now time.Time) *packet.Writer {
	s := b.nextLesson(now)
	if s == nil {
		return nil
	}
	b.lessons[s.SkillID] = now.Add(retryEvery)
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_BUYABLE_SPELL)
	w.WriteH(1)
	w.WriteD(s.SkillID)
	return w
}

// nextLesson 是現在買得起、學得會、又用得到的下一個魔法。
func (b *companion) nextLesson(now time.Time) *data.SkillInfo {
	var best *data.SkillInfo
	for _, tier := range skillcalc.SpellTiers(b.class) {
		if int(b.level) < tier.MinCharLevel || !b.afford(int64(tier.Cost), 3) {
			continue
		}
		for _, s := range b.crew.book.skills.All() {
			if s.SkillLevel < tier.MinSkillLevel || s.SkillLevel > tier.MaxSkillLevel || b.knows(s) || !useful(s) || now.Before(b.lessons[s.SkillID]) {
				continue
			}
			if best == nil || s.SkillID < best.SkillID {
				best = s
			}
		}
	}
	return best
}

// useful 判斷機器人會不會用這個魔法。
func useful(s *data.SkillInfo) bool {
	return attackSpell(s) || slices.Contains(healSpells, s.SkillID) ||
		slices.ContainsFunc(buffGroups, func(g []int32) bool { return slices.Contains(g, s.SkillID) })
}

// bestAttack 是目前魔力放得出來、傷害最高的攻擊魔法；至少留一半魔力給補血。
func (b *companion) bestAttack() *data.SkillInfo {
	if b.crew.book == nil {
		return nil
	}
	var best *data.SkillInfo
	for _, s := range b.crew.book.skills.All() {
		if !attackSpell(s) || !b.knows(s) || int32(s.MpConsume) > b.mp/2 || int32(s.HpConsume) >= b.hp/4 && s.HpConsume > 0 {
			continue
		}
		if best == nil || spellDamage(s) > spellDamage(best) || spellDamage(s) == spellDamage(best) && s.MpConsume < best.MpConsume {
			best = s
		}
	}
	return best
}

// bestHeal 是目前放得出來最強的治癒術。
func (b *companion) bestHeal() *data.SkillInfo {
	if b.crew.book == nil {
		return nil
	}
	for _, id := range slices.Backward(healSpells) {
		if s := b.crew.book.skills.Get(id); b.knows(s) && int32(s.MpConsume) <= b.mp {
			return s
		}
	}
	return nil
}

// cast 是對某個人放的一個魔法。
type cast struct{ skill, target int32 }

// buff 替 target 補上已經過期的輔助魔法。
func (b *companion) buff(now time.Time, target int32, at point) *packet.Writer {
	if b.crew.book == nil || b.target != 0 || b.mp*2 < b.maxMP {
		return nil
	}
	for _, group := range buffGroups {
		for _, id := range slices.Backward(group) {
			s := b.crew.book.skills.Get(id)
			if !b.knows(s) || target != b.id && s.Target != "buff" {
				continue // 有些魔法只能對自己放
			}
			aim := target
			if slot, ok := itemBuffs[id]; ok { // 目標是身上的裝備
				i := b.wearing(slot)
				if i < 0 {
					continue
				}
				aim = b.bag[i].id
			}
			key := cast{id, aim}
			if int32(s.MpConsume) <= b.mp && int32(s.HpConsume) < b.hp/4+1 && now.After(b.buffed[key]) {
				b.buffed[key] = now.Add(time.Duration(s.BuffDuration) * time.Second * 9 / 10)
				return castSpell(id, aim, at)
			}
			break
		}
	}
	return nil
}
