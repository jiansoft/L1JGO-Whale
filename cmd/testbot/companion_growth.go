package main

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/l1jgo/server/internal/charcalc"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/expcalc"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// ============================================================
// 自己練功：指定目標等級時，先各自練到那一級再去找主人；
// 不斷整理背包，免得太重而不能戰鬥，並定時回報每個人的近況。
// ============================================================

const (
	loadComfort = 100  // 負重超過這個值就丟掉用不到的東西
	loadTidy    = 50   // 編隊練功時要背很多水，早一點就丟
	loadNoRegen = 120  // 伺服器在這個負重以上不會自然回血回魔
	loadSlack   = 5    // 丟水時多丟這麼多，免得撿幾樣東西又太重
	loadNoFight = 190  // 再重一點（197）就不能攻擊，值錢的也得丟
	loadNoHit   = 197  // 伺服器在這個負重以上不讓人攻擊
	titleLevel  = 40   // 這一級以上可以替自己設稱號
	arrowsMost  = 1000 // 太重時最多留幾支箭
	hastesMost  = 20   // 太重時最多留幾瓶自我加速藥水
	sundryMost  = 10   // 太重時，其他的藥水與卷軸每種最多留幾個
	lightArm    = 60   // 備用武器超過這個重量就算重：一把一百二十的戰斧等於少背十五瓶水

	worthSelling = 300 // 太重時，用不到的東西加起來賣得到這麼多錢才特地跑一趟

	expStall = 10 * time.Minute // 這麼久沒有經驗就提醒
	chokeFor = 10 * time.Minute // 沒水又重到背不動這麼久，用不到的東西就不等賣了
)

// squadUntil 是跟大家一起練到幾級。妖精與黑暗妖精練到 strongFrom 級以後，自己到處練比較快：
// 正式伺服器上整隊出征時，妖精的經驗少三成、黑暗妖精少兩成；騎士與龍騎士相反，整隊比較快。
func (b *companion) squadUntil() int {
	if b.class == classElf || b.class == classDarkElf {
		return min(b.crew.cfg.goal, strongFrom)
	}
	return b.crew.cfg.goal
}

// growing 判斷是不是還沒練到指定的等級，而且主人沒有另外交代事情。
func (b *companion) growing() bool {
	return b.level > 0 && (b.elite() || b.seceder || int(b.level) < b.squadUntil()) && b.onOwn()
}

// provident 判斷要不要照練功的量帶水、清掉用不到的重東西：自己練功時，以及練到指定的等級了但是主人不在時。
// 後面這種人自己到處打怪，經驗比編隊多一倍，所以不算 growing，只有水要多帶：以前平均只有九瓶，喝完就一直倒下。
func (b *companion) provident() bool { return b.growing() || b.orphaned() && b.onOwn() }

// orphaned 判斷是不是練到指定的等級了，卻不知道主人在哪裡，沒有人可以找。
func (b *companion) orphaned() bool {
	if b.crew.cfg.goal == 0 || int(b.level) < b.squadUntil() {
		return false
	}
	_, known := b.crew.whereabouts(time.Now())
	return !known
}

// graduating 判斷該不該回新手村領修練場管理員的第二次升級。他送的是升下一級要的經驗，
// 12 級是最後的機會，也送得最多。升到 13 級就不能再待在隱藏之谷，所以留到快升級時才領。
// 人在外面又沒有卷軸可以回去的就不領了，繼續跟隊伍練功。
func (b *companion) graduating() bool {
	return b.crew.book != nil && b.growing() && b.level == tutorBelow-1 && b.outfits < uniformTries &&
		b.exp >= int64(expcalc.ForLevel(tutorBelow))-lastLesson && (inValley(b.mapID) || b.count(valleyScrollID) > 0)
}

// ---------- 留在隱藏之谷 ----------

const (
	valleyCave      = 86 // 隱藏之谷地監，走進去之後只能用卷軸出來
	caveLevel       = 8  // 幾級以後才進去
	cavePotions     = 10
	caveScrolls     = 2 // 一張回來，一張留給修練場管理員那一次
	cavePotionsLeft = 4 // 在裡面剩幾瓶水就回來補

	lastLesson = 700 // 12 級時離 13 級剩多少經驗就去找修練場管理員；打一群怪大約三四百
)

// nestling 判斷是不是正在隱藏之谷練功：13 級以前這裡有免費的治療與加速，怪物也多，不急著離開。
func (b *companion) nestling() bool {
	return b.growing() && !b.grown() && inValley(b.mapID)
}

// homesick 判斷該不該用卷軸回隱藏之谷：人在外面，或是在地監裡水快喝完了。
func (b *companion) homesick() bool {
	if !b.growing() || b.level >= tutorBelow || b.mapID == beginnerMap || b.count(valleyScrollID) == 0 {
		return false
	}
	if b.weaned { // 從地監出來，再去別的地方
		return b.mapID == valleyCave
	}
	if b.mapID != valleyCave && b.nextEnlist.IsZero() { // 剛上線，還沒決定要在哪裡練，不要先用掉一張
		return false
	}
	return b.mapID != valleyCave || b.potions() <= cavePotionsLeft
}

// suitable 判斷現在適不適合搭這一道門。
func (b *companion) suitable(g gate) bool {
	if b.closed(g.toMap, time.Now()) || b.crew.sealed(g) {
		return false
	}
	if g.toMap == valleyCave && g.mapID == beginnerMap {
		return b.nestling() && b.level >= caveLevel && b.potions() >= cavePotions && b.count(valleyScrollID) >= caveScrolls
	}
	if (g.toMap == silveriaMap || g.toMap == silentMap && !g.stepped()) && !b.soldAt(g.toMap) {
		return false // 只有要買那裡的東西時才去
	}
	if g.toMap == cavernMap && b.level < strongFrom {
		return false
	}
	if g.mapID == cavernMap && g.toMap == fortressMap && b.cavebound() {
		return false // 西邊的洞口沿路有六十幾隻會主動打人的怪物，東邊只有十幾隻
	}
	if g.toMap == cavernMap && g.mapID == rally.mapID && b.squadding() && !slices.Contains(deepWilds, camps[b.camp].mapID) {
		return false // 基地在大陸的不要進去找困在裡面的隊長，那裡沒有水，會一起倒下
	}
	if island := camps[islandCamp].mapID; g.toMap == island && g.mapID == rally.mapID {
		return b.hosting || b.camp == islandCamp && b.level <= isleMax(b.class) // 一趟要五百元以上，只有去收人的盟主和要回去練功的才搭
	}
	if b.growing() && b.level <= isleMax(b.class) && g.mapID == camps[islandCamp].mapID && g.toMap == rally.mapID {
		return b.settled() // 去了大陸就回不到說話之島
	}
	return !b.nestling() || g.toMap == beginnerMap || g.toMap == valleyCave
}

// ---------- 挑對手 ----------

const (
	pickiness  = 0.4              // 划算程度不到最近打過的幾成，就不特地去打
	settleHalf = 15 * time.Second // 每過多久，標準降為一半
	slowest    = 2 * time.Hour    // 照這個速度練，超過這麼久才升一級的怪物不理牠，例如村裡會跑的狗
	fairShare  = 40               // 等級的平方除以這個數，是最多要求每秒幾點經驗：50 級以上升一級要三千多萬，照上面算什麼怪物都不值得打
)

// standard 是現在至少要多划算（每秒幾點經驗）才值得去打。自己練功時不為了一點點經驗繞路，
// 繼續往前走比較快遇到好的；一直沒遇到時標準會越來越低。
func (b *companion) standard(now time.Time) float64 {
	if !b.growing() || b.level < leaveLevel {
		return 0
	}
	need := expcalc.ForLevel(int(b.level)+1) - expcalc.ForLevel(int(b.level))
	least := min(float64(need)/slowest.Seconds(), float64(b.level)*float64(b.level)/fairShare)
	return max(least, pickiness*b.lastPrize*math.Exp2(-now.Sub(b.prizedAt).Seconds()/settleHalf.Seconds()))
}

// ---------- 補血 ----------

const (
	stockLow   = 12   // 自己練功時，少於幾瓶就去買
	stockFull  = 60   // 一次買到幾瓶
	cavernLow  = 30   // 大洞穴沒有商店，走出去要三百多步，剩這麼多就要回去買
	cavernFull = 120  // 去大洞穴時一次帶幾瓶
	stockGold  = 1500 // 至少留這麼多錢，不全部拿去買水

	treatClose = 9 * time.Second // 走這麼近就到新手導師時，回去補比喝水划算
)

// thirstyBelow 與 stockUpTo 是補水的下限與目標。自己練功時多帶一點，才不會一直往返。
func (b *companion) thirstyBelow() int32 {
	switch {
	case b.bracing(time.Now()):
		return siegeLow
	case b.remote():
		return cavernLow
	case b.single() && !b.delving:
		return b.ration()
	case b.squadding() && !b.delving && camps[b.camp].water > 0: // 要走很久才到，出發前先買夠
		return camps[b.camp].water
	case b.provident() && b.level >= leaveLevel:
		return stockLow
	}
	return potionsLow
}

func (b *companion) stockUpTo() int32 {
	if b.provident() && b.level >= leaveLevel && b.count(adenaID) > stockGold {
		if b.realm().castle != 0 { // 守城要很多水
			return siegeFull
		}
		if b.remote() || b.single() || b.squadding() && camps[b.camp].water > 0 { // 走十分鐘才到，水喝完又要走一趟
			return cavernFull
		}
		return stockFull
	}
	return potionsFull
}

// remote 判斷是不是在大洞穴練功，或正要去：那裡買不到水，用卷軸也只回得到洞穴裡的村莊。
func (b *companion) remote() bool {
	return b.growing() && b.level >= strongFrom && (b.mapID == cavernMap || b.squadding() && camps[b.camp].mapID == cavernMap)
}

const (
	healedPart  = 9                // 血回到十分之幾才出村
	healPatient = 20 * time.Minute // 最多在村裡養多久；回不了血時也不能一直站著
)

// stranded 判斷是不是在買不到水的村莊：大洞穴，或付不起傳送費離開的歐姆地監。
func (b *companion) stranded() bool {
	return b.mapID == cavernMap || b.mapID == oumMap && b.count(adenaID) < oumFare*fareShare
}

// recuperate 倒下後在買不到水的村莊養血：重生時只有一成不到的血，又沒有水，走出去沒幾步就又倒下。村莊是安全區。
func (b *companion) recuperate(now time.Time) bool {
	if !b.stranded() || b.crew.maps == nil || b.potions() > potionsLow || b.hp*10 >= b.maxHP*healedPart ||
		b.regen() == 0 || !b.crew.maps.IsSafetyZone(b.mapID, b.at.x, b.at.y) || len(b.attackers(now)) > 0 {
		b.healBy = time.Time{}
		return false
	}
	if b.healBy.IsZero() {
		b.healBy = now.Add(healPatient)
	}
	return now.Before(b.healBy)
}

// reserve 是沒有怪的時候至少留幾瓶水，剩這麼多就坐著回血。自己練功時水喝完再買，坐著太花時間。
func (b *companion) reserve() int32 {
	if b.growing() && b.level >= leaveLevel {
		return cavePotionsLeft
	}
	return potionsLow * 2
}

// selfHealing 判斷血不夠時該不該自己喝水，而不是走回新手導師那裡：來回一趟要一分多鐘，夠打好幾隻怪了。
func (b *companion) selfHealing() bool {
	return b.growing() && b.level >= leaveLevel && b.potions() > potionsLow && b.roundTrip(place{b.mapID, b.at})/2 > treatClose.Seconds()
}

// ---------- 收支 ----------

const (
	sipHeals  = 15   // 一瓶治癒藥水大約補多少血
	sipPrice  = 48.0 // 買一瓶大約多少錢，稅算在內
	nestEgg   = 1000 // 留著應急的錢，不算進能花在水上的
	spendOver = 3600 // 手上的錢與水打算用幾秒，不會一下子就喝光
)

// regen 是站著不動時每秒自然回多少血；走路時減半，打架時只剩四分之一。
func (b *companion) regen() float64 {
	if b.load >= loadNoRegen {
		return 0
	}
	most := 1
	if b.level > 11 && b.con >= 14 {
		most = min(b.con-12, 14)
	}
	return float64(1+most) / 2 / float64(charcalc.HPRegenInterval(int(b.level), b.class))
}

// mend 估計打完一場之後，要坐多久才能把受的傷補回來。
// 怪物掉的錢可以換成水，存款則攤開來慢慢用；兩樣都沒有時只能等自然回血，所以不能挑會受重傷的怪。
func (b *companion) mend(damage, fight, loot float64) float64 {
	savings := float64(max(b.count(adenaID)-nestEgg, 0))/sipPrice*sipHeals + float64(b.potions())*sipHeals
	steady := savings / spendOver
	natural := b.regen()
	left := damage - loot/sipPrice*sipHeals - (steady+natural/4)*fight
	return max(left, 0) / max(steady+natural, 0.05)
}

// ---------- 背包 ----------

const (
	pawnBelow  = 60_000 // 自己練功時，錢比這個少就把強化卷軸賣掉換水與裝備
	jewel      = 10_000 // 值這麼多錢的東西，值得特地跑一趟去賣
	haul       = 3_000  // 一個人練功時，用不到的一整疊值這麼多錢也跑一趟
	fewWater   = 5      // 背不動這麼多瓶水時就不特地去買
	waterWorth = 12     // 每一份重量的治癒藥水大約值多少錢

	blindPotionID = 40025  // 黑色藥水，喝了看不見
	wisePotionID  = 40016  // 慎重藥水
	morphScrollID = 40088  // 變形卷軸
	steadyDrop    = 50_000 // 掉落機率（百萬分之幾）高於這個才算穩定的收入
)

// 污濁蘑菇這類怪物放的毒霧，傷害不在技能表裡：站在裡面會一直中毒。
const (
	fumesSkillID = 20011
	fumesHurt    = 60.0
)

// pawns 判斷強化卷軸要不要賣掉：一張能換幾百瓶水，窮的時候比強化普通的裝備有用。
func (b *companion) pawns() bool {
	return b.growing() && b.count(adenaID) < pawnBelow
}

// treasure 是身上最值得特地去賣的東西，沒有時是 0。
func (b *companion) treasure(now time.Time) int32 {
	if !b.growing() || !b.grown() {
		return 0
	}
	best, most := int32(0), int32(0)
	for _, it := range b.bag {
		n := b.excess(it)
		if n == 0 {
			continue
		}
		price := b.crew.book.price[it.info.ItemID]
		if price < jewel && (price*n < haul || b.teamed() || now.Before(b.nextHaul)) {
			continue
		}
		if price*n > most {
			best, most = it.info.ItemID, price*n
		}
	}
	return best
}

// buys 判斷商店收不收購這種東西。
func buys(shop *data.Shop, itemID int32) bool {
	return slices.ContainsFunc(shop.PurchasingItems, func(p *data.ShopItem) bool { return p.ItemID == itemID && p.PurchasingPrice > 0 })
}

// canCarry 是還能背幾瓶治癒藥水，不會重到不能自然回血。
func (b *companion) canCarry() int32 {
	info := b.crew.book.items.Get(healPotionID)
	if info == nil || info.Weight <= 0 {
		return potionsFull
	}
	return b.countIn(loadNoRegen-1-int(b.load), info.Weight)
}

// countIn 是這麼多負重（0～242）等於幾個重量是 weight 的道具。
func (b *companion) countIn(load int, weight int32) int32 {
	room := int64(max(load, 0)) * int64(world.MaxWeight(int16(b.str), int16(b.con))) * 1000 / 242
	return int32(room / int64(max(weight, 1)))
}

// weightOf 是一疊道具的重量。
func weightOf(it bagItem) int64 {
	return int64(it.info.Weight) * int64(max(it.count, 1)) / 1000
}

// useless 判斷這件東西自己用不用得到。
func (b *companion) useless(it bagItem) bool {
	if it.info == nil || it.equipped || it.gift || it.enchant != 0 || b.errand.item == it.info.ItemID {
		return false
	}
	if it.info.Category == data.CategoryEtcItem {
		switch it.info.ItemType {
		case "arrow":
			return b.class != classElf
		case "light", "wand":
			return true
		case "food":
			return !b.hungry()
		case "material", "gem":
			return !b.reagent(it.info.ItemID)
		case "spellbook":
			return !b.wantsBook(it) && !b.bespoken(it)
		}
		switch it.info.ItemID {
		case weaponScrollID, armorScrollID:
			return b.pawns() && b.polish(it.info.ItemID) < worthPolish
		case blindPotionID:
			return true
		}
		if e := tonic(it); e != nil && e.Type == "brave" && !braves(e, b.class) && b.load >= loadComfort { // 喝了沒有用，不重的時候留著給隊友
			return true
		}
		return it.info.ItemID == quiverID && b.class != classElf
	}
	if b.gain(it.info, it.enchant) > 0 || b.tempering(it) || b.bespoken(it) || b.staked(it) {
		return false
	}
	return it.info.Category != data.CategoryWeapon || !b.sidearm(it) && !b.studying()
}

// wantsBook 判斷這本技能書要不要留著：自己以後學得會，或隊友快學得會。同一種只留一本。
func (b *companion) wantsBook(it bagItem) bool {
	if slices.ContainsFunc(b.bag, func(other bagItem) bool { return other.info == it.info && other.id < it.id }) {
		return false
	}
	if s, _ := b.crew.book.lesson(it, b.class); s != nil && !b.knows(s) {
		return true
	}
	for _, p := range b.followers() {
		if b.serves(it, p.class, p.level, p.spells) {
			return true
		}
	}
	return false
}

// sidearm 判斷是不是妖精箭用完時要拿的武器，只留一把：先挑輕的，再挑打得痛的。只有重的時，背得動才留著。
func (b *companion) sidearm(it bagItem) bool {
	if b.class != classElf || it.info.Type == "bow" || !usable(it.info, b.class, b.level) {
		return false
	}
	heavy := func(it bagItem) bool { return it.info.Weight > lightArm*1000 }
	if heavy(it) && !it.equipped && b.load >= loadComfort {
		return false
	}
	return !slices.ContainsFunc(b.bag, func(other bagItem) bool {
		return other.id != it.id && other.info != nil && other.info.Category == data.CategoryWeapon && other.info.Type != "bow" && usable(other.info, b.class, b.level) &&
			cmp.Or(compareBool(heavy(it), heavy(other)), cmp.Compare(b.force(other.info, other.enchant), b.force(it.info, it.enchant)), cmp.Compare(it.id, other.id)) > 0
	})
}

// hoard 是新手給的消耗品留幾個就夠；一次給很多，力氣小的職業光背這些就不會自然回血，也背不動水。
var hoard = map[int32]int32{ivoryHasteID: 8, ivoryHomeID: 8, ivoryTeleportID: 8}

// idle 是打怪常常撿到、自己卻用不到的消耗品，商店收的價錢不低：各留幾個就好，其他的賣掉換水與裝備。
// 復活卷軸只用來救主人；解除咀咒的卷軸只有穿到受詛咒的裝備時才用。
var idle = map[int32]int32{morphScrollID: 0, wisePotionID: 0, reviveScrollID: 1, uncurseID: 2}

// surplus 是這一疊裡多出來、可以丟掉的數量。
func (b *companion) surplus(it bagItem) int32 {
	if b.useless(it) || b.choking && b.ballast(it) {
		return max(it.count, 1)
	}
	if it.info == nil || it.gift || b.load < heavyLoad && !b.squadding() {
		return 0
	}
	if b.load >= loadNoRegen { // 重到不能回血甚至不能攻擊，帶太多的消耗品也得丟
		switch power := it.heals; {
		case it.info.ItemType == "arrow":
			return min(it.count, max(b.arrows()-arrowsMost, 0))
		case it.info.ItemID == hastePotionID:
			return max(it.count-hastesMost, 0)
		case power > 0 && b.potionsAbove(power) >= b.stockUpTo(): // 有夠多補得比較快的水，小瓶的只是佔重量
			return max(it.count, 1)
		case power > 0 && b.potions() > potionsFull: // 水再多也只補得回一部分，丟到剛好能自己回血回魔就好
			return min(it.count, b.countIn(int(b.load)-loadNoRegen+loadSlack, it.info.Weight), b.potions()-potionsFull)
		}
	}
	if keep, limited := hoard[it.info.ItemID]; limited {
		return max(it.count-keep, 0)
	}
	sundry := (it.info.ItemType == "potion" || it.info.ItemType == "scroll") && it.heals == 0
	if b.load < loadNoRegen || !sundry || it.info.ItemID == hastePotionID || it.info.ItemID == weaponScrollID || it.info.ItemID == armorScrollID {
		return 0
	}
	return max(it.count-sundryMost, 0)
}

// potionsAbove 是一瓶補得比 power 多的治癒藥水總共有幾瓶。
func (b *companion) potionsAbove(power int32) (total int32) {
	for _, it := range b.bag {
		if it.heals > power {
			total += max(it.count, 1)
		}
	}
	return total
}

// unburden 背太重時把一樣用不到的東西丟進垃圾桶，先丟最重又最不值錢的；不用丟時是 nil。
// 賣得掉的留著拿去商店，重到不能回血又賣不到多少錢、重到快不能攻擊，或佔掉背水的位子時才丟。
func (b *companion) unburden(now time.Time) *packet.Writer {
	b.choking = b.choked(now)
	comfort := byte(loadComfort)
	if b.squadding() {
		comfort = loadTidy
	}
	if b.load <= comfort || now.Before(b.nextDiscard) {
		return nil
	}
	b.nextDiscard = now.Add(time.Second)
	worst, most := -1, 0.0
	for i, it := range b.bag {
		it.count = b.surplus(it)
		if now.Before(b.kept[it.id]) || it.count == 0 || weightOf(it) < 2 || b.offering(b.bag[i], now) {
			continue
		}
		price := b.crew.book.price[it.info.ItemID] * max(it.count, 1)
		if price > 0 && !(b.choking && price < haul && (b.useless(b.bag[i]) || b.ballast(b.bag[i]))) && (b.load < loadNoRegen || b.load < loadNoFight && b.useless(b.bag[i]) && b.laden()) {
			continue
		}
		if v := float64(weightOf(it)) / float64(price+10); v > most {
			worst, most = i, v
		}
	}
	if worst < 0 {
		return nil
	}
	b.kept[b.bag[worst].id] = now.Add(retryEvery) // 有些東西不能丟，不要一直試
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_DESTROY_ITEM)
	w.WriteD(b.bag[worst].id)
	w.WriteD(b.surplus(b.bag[worst]))
	return w
}

// choked 判斷是不是快沒水了，卻重到背不動，而且已經有 chokeFor 這麼久。
// 這時用不到的東西不等賣了，強化過的也不留：倒下一次的損失大多了。
func (b *companion) choked(now time.Time) bool {
	if b.crew.book == nil || !b.squadding() && !b.orphaned() || b.potions() > potionsLow || b.canCarry() >= fewWater {
		b.chokedAt = time.Time{}
		return false
	}
	if b.chokedAt.IsZero() {
		b.chokedAt = now
	}
	return now.Sub(b.chokedAt) >= chokeFor
}

// ballast 判斷是不是用不到的重裝備。useless 不算強化過的，平常留著給血盟的人；沒水又背不動時只是佔位子。
func (b *companion) ballast(it bagItem) bool {
	return it.info != nil && !it.equipped && !it.gift && it.info.Category != data.CategoryEtcItem && it.info.Weight > lightArm*1000 &&
		b.gain(it.info, it.enchant) <= 0 && !b.tempering(it) && !b.bespoken(it) && !b.sidearm(it)
}

// style 替自己設稱號；已經有稱號就不改，那可能是盟主或主人取的。
func (b *companion) style(now time.Time) *packet.Writer {
	if b.honor == "" || b.title != "" || b.level < titleLevel || now.Before(b.nextHonor) {
		return nil
	}
	b.nextHonor = now.Add(retryEvery)
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_TITLE)
	w.WriteS(b.charName)
	w.WriteS(b.honor)
	return w
}

// laden 判斷是不是重到不能回血了，用不到的東西加起來又值得跑一趟去賣。
func (b *companion) laden() bool {
	if b.load < loadNoRegen {
		return false
	}
	total := int64(0)
	for _, it := range b.bag {
		if n := b.excess(it); n > 0 {
			total += int64(b.crew.book.price[it.info.ItemID]) * int64(n)
		}
	}
	return total >= worthSelling
}

// ---------- 回報 ----------

// progress 記下一個機器人這次執行的進展。
type progress struct {
	level    byte
	exp      int64
	from     int64 // 第一次看到時的經驗值
	since    time.Time
	gained   time.Time // 最近一次得到經驗
	deaths   int
	reported int64 // 上次回報時的經驗值
	warned   time.Time
	spent    map[string]int // 上次回報之後，做每種事花了幾秒
}

// pastime 是現在正在做哪一類的事，用來看時間都花在哪裡。
func (b *companion) pastime(now time.Time) string {
	enemy, fighting := b.actors[b.target]
	switch {
	case b.hp <= 0:
		return "倒地"
	case now.Before(b.fleeUntil):
		return "逃跑"
	case b.drilling:
		return "木人"
	case fighting && b.at.distance(enemy.at) <= b.reach():
		return "打怪"
	case fighting:
		return "追怪"
	case b.trip.why == whyTreat:
		return "治療"
	case b.trip.why == whyShop || b.store.shop != nil:
		return "買賣"
	case !b.restUntil.IsZero():
		return "休息"
	case !b.huddleBy.IsZero():
		return "整隊休息"
	case now.Before(b.rallyBy):
		return "集合"
	case b.hemmed:
		return "被圍住"
	case now.Before(b.asideTill):
		return "讓路"
	case b.hosting && b.trip.why == "":
		return "招人"
	case b.trip.why == whySquad:
		return "歸隊"
	case b.captain != "" && b.trip.why == "":
		return "跟隨"
	case b.waiting:
		return "等人"
	case b.trip.why == whyHunt && b.trip.far:
		return "趕路"
	case b.trip.why == whyHunt:
		return "巡邏"
	case b.trip.why != "":
		return "辦事"
	}
	return "閒晃"
}

// timetable 依花的時間由多到少，列出各種事占的百分比。
func (p *progress) timetable() string {
	total := 0
	for _, n := range p.spent {
		total += n
	}
	kinds := slices.SortedFunc(maps.Keys(p.spent), func(a, b string) int { return cmp.Compare(p.spent[b], p.spent[a]) })
	var parts []string
	for _, k := range kinds[:min(4, len(kinds))] {
		parts = append(parts, fmt.Sprintf("%s%d", k, p.spent[k]*100/max(total, 1)))
	}
	return strings.Join(parts, " ")
}

// watch 每隔 every 印出所有機器人的近況；升級、倒下與太久沒進展時馬上印。
func (c *crew) watch(done <-chan struct{}, every time.Duration) {
	seen := map[string]*progress{}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	next := time.Now().Add(every)
	for {
		select {
		case <-done:
			return
		case <-tick.C:
		}
		now := time.Now()
		full := now.After(next)
		if full {
			next = now.Add(every)
			fmt.Printf("── %s ──\n", now.Format("15:04:05"))
		}
		for _, b := range c.everyone() {
			if line := b.bulletin(seen, full, every, now); line != "" {
				fmt.Println(line)
			}
		}
		if full && c.book != nil {
			for _, line := range c.ranking(5) {
				fmt.Println(line)
			}
			fmt.Println(c.clanReport())
			if line := c.wardReport(); line != "" {
				fmt.Println(line)
			}
			if line := c.mentorReport(); line != "" {
				fmt.Println(line)
			}
			if line := c.fund.report(); line != "" {
				fmt.Println(line)
			}
			if c.kiteShare() != kiteGuess {
				fmt.Printf("◎ 邊退邊打只挨到 %.0f%% 的傷害\n", c.kiteShare()*100)
			}
		}
	}
}

// everyone 是現在上線的機器人，依名稱排列。
func (c *crew) everyone() []*companion {
	c.mu.Lock()
	defer c.mu.Unlock()
	team := make([]*companion, 0, len(c.members))
	for _, b := range c.members {
		team = append(team, b)
	}
	slices.SortFunc(team, func(a, b *companion) int { return cmp.Compare(a.label, b.label) })
	return team
}

// bulletin 更新一個機器人的進展，回傳要印的內容，沒有時是空的。
func (b *companion) bulletin(seen map[string]*progress, full bool, every time.Duration, now time.Time) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.maxHP == 0 || b.expSince.IsZero() && b.exp == 0 {
		return ""
	}
	p := seen[b.charName]
	if p == nil {
		p = &progress{spent: map[string]int{}, level: b.level, exp: b.exp, from: b.exp, reported: b.exp, since: now, gained: now}
		seen[b.charName] = p
	}
	p.spent[b.pastime(now)]++
	var lines []string
	if b.exp > p.exp {
		p.gained = now
	}
	p.exp = b.exp
	if b.level != p.level {
		lines = append(lines, fmt.Sprintf("★ %s %s %d → %d 級", now.Format("15:04:05"), b.charName, p.level, b.level))
		p.level = b.level
	}
	if b.deaths > p.deaths {
		lines = append(lines, fmt.Sprintf("✗ %s %s 第 %d 次倒下 %s", now.Format("15:04:05"), b.charName, b.deaths, b.lastDeath))
	}
	p.deaths = b.deaths
	if now.Sub(p.gained) > expStall && now.Sub(p.warned) > expStall {
		p.warned = now
		lines = append(lines, fmt.Sprintf("！ %s %s 已經 %d 分鐘沒有經驗 %s", now.Format("15:04:05"), b.charName, int(now.Sub(p.gained).Minutes()), b.doing(now)))
	}
	if full {
		weapon := "空手"
		if i := b.wearing(world.SlotWeapon); i >= 0 {
			weapon = b.bag[i].name
		}
		follows := ""
		if b.captain != "" {
			follows = " 跟" + b.captain + b.delveNote()
		} else if b.squadding() && b.hermit(now) && !camps[b.camp].deep() {
			follows = " 自己練"
		}
		if info := b.crew.book.items.Get(b.desire.item); info != nil {
			follows += " 想買" + info.Name
		}
		lines = append(lines, fmt.Sprintf("  %s 職%d %d級 經%d 每分+%.0f 平均%.0f 血%d/%d 魔%d/%d 水%d 金%d 重%d 袋%d 飽%d 防%d 快%d%d 持%s 殺%d 亡%d 基%d 在%s(%d,%d,%d) %s%s ｜%s",
			b.charName, b.class, b.level, b.exp, float64(b.exp-p.reported)/every.Minutes(), float64(b.exp-p.from)/max(now.Sub(p.since).Minutes(), 1),
			b.hp, b.maxHP, b.mp, b.maxMP, b.potions(), b.count(adenaID), b.load, b.count(potionBagID)+b.count(potionCaseID), b.food*100/foodFull, b.ac, b.haste, b.brave, weapon, b.kills, b.deaths, b.camp,
			b.crew.book.placeName(place{b.mapID, b.at}), b.at.x, b.at.y, b.mapID, b.doing(now), follows, p.timetable()))
		p.reported = b.exp
		clear(p.spent)
	}
	return strings.Join(lines, "\n")
}
