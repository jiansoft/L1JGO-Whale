package system

import (
	"fmt"
	"slices"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/itemflow"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/parallel"
	"github.com/l1jgo/server/internal/world"
)

// 道具流向的原因。封包處理的預設原因見 packetReasons。
const (
	reasonDrop          = "打怪掉落"
	reasonShoot         = "射擊消耗"
	reasonWeaponEffect  = "武器特效消耗"
	reasonPKDrop        = "PK 死亡掉落"
	reasonDeathDrop     = "死亡掉落"
	reasonEnchantBreak  = "強化失敗消失"
	reasonDestroyScroll = "毀滅盔甲的卷軸"
	reasonTrade         = "交易完成"
	reasonTradeCancel   = "交易取消歸還"
	reasonPickup        = "撿取"
	reasonShopItem      = "個人商店道具"
	reasonShopGold      = "個人商店金幣"
	reasonDeposit       = "存入倉庫"
	reasonWithdraw      = "領出倉庫"
	reasonCastleGift    = "攻城獎勵"
	reasonFishing       = "釣魚"
	reasonTimeUp        = "使用時間用完"
	reasonLeave         = "離線"
	reasonSystem        = "系統處理"
	reasonUse           = "使用道具"
	reasonDestroy       = "刪除道具"
	reasonShop          = "商店買賣"
	reasonNpcAction     = "NPC 動作"
)

// fareMost 是付給 NPC 的錢不到多少就當成傳送費那類的零錢，不用記。
const fareMost = 2000

// RoutineFlow 回報哪些變動天天都在發生、對查問題沒有幫助，不用寫進道具流向紀錄：打怪撿到的金幣、傳送費，
// 以及箭、食物、燈、一般藥水與傳送卷軸的掉落、使用、買賣與刪除。這些佔了一半以上的紀錄。
// 交易、倉庫、丟棄、撿取不論是什麼都要記；金幣被漏記的部分，從下一筆的剩餘數量看得出來。
func RoutineFlow(items *data.ItemTable) func(reason string, itemID int32, delta int64) bool {
	return func(reason string, itemID int32, delta int64) bool {
		switch reason {
		case reasonNpcAction:
			return itemID == world.AdenaItemID && delta < 0 && delta > -fareMost
		case reasonDrop:
			return itemID == world.AdenaItemID || everydayItem(items.Get(itemID))
		case reasonShoot, reasonUse, reasonShop, reasonDestroy:
			return everydayItem(items.Get(itemID))
		}
		return false
	}
}

// 不值錢的東西：商店最多付不到 junkOffer 元，或是沒有商店收購的裝備、防禦不超過 junkAC、傷害不超過 junkDmg，也沒有任何加成。
const (
	junkOffer = 5000
	junkAC    = 5
	junkDmg   = 10
)

// JunkFlow 回報撿到或刪除的是不是不值錢的東西，見 itemflow.Recorder.Junk。打到又馬上刪掉的裝備，佔了四成的紀錄。
func JunkFlow(items *data.ItemTable, shops *data.ShopTable) func(reason string, itemID int32) bool {
	known := map[int32]bool{}
	return func(reason string, itemID int32) bool {
		if reason != reasonDrop && reason != reasonDestroy {
			return false
		}
		junk, seen := known[itemID]
		if !seen {
			junk = worthless(items.Get(itemID), shops)
			known[itemID] = junk
		}
		return junk
	}
}

// worthless 回報 info 是不是不值錢；祝福的，以及沒有商店收購的書和材料都算值錢。
func worthless(info *data.ItemInfo, shops *data.ShopTable) bool {
	if info == nil || info.Bless == 0 {
		return false
	}
	if offer := shops.BestOffer(info.ItemID % 100000); offer >= 0 { // 受詛咒的編號多二十萬
		return offer < junkOffer
	}
	if info.Category == data.CategoryEtcItem {
		return false
	}
	bonus := info.AddStr | info.AddCon | info.AddDex | info.AddInt | info.AddWis | info.AddCha | info.AddHP | info.AddMP | info.AddHPR | info.AddMPR |
		info.AddSP | info.MDef | info.DefFire | info.DefWater | info.DefWind | info.DefEarth | info.RegistStun | info.RegistStone | info.RegistSleep |
		info.RegistFreeze | info.RegistSustain | info.RegistBlind | info.DmgReduction | info.DoubleDmgChance | info.DiceHP | info.DiceMP |
		info.WeightReduction | info.MagicDmgMod | info.BowHitMod | info.BowDmgMod
	return bonus == 0 && max(info.AC, -info.AC) <= junkAC && max(info.DmgSmall, info.DmgLarge) <= junkDmg
}

// everydayItem 回報 info 是不是用完再買就好的消耗品。藥水裡有萬能藥這種貴重的，所以只列一般的。
func everydayItem(info *data.ItemInfo) bool {
	if info == nil {
		return false
	}
	switch info.Type {
	case "arrow", "sting", "food", "light":
		return true
	}
	switch id := info.ItemID % 100000; id { // 祝福與詛咒的藥水、卷軸編號多十萬、二十萬
	case 40079, 40095, 40099, 40100: // 傳送回家、瞬間移動（含象牙塔的）
		return true
	default:
		return id >= 40010 && id <= 40030 // 治癒藥水到象牙塔加速藥水
	}
}

// packetReasons 是處理完各種封包後，背包有變動時的預設原因。
var packetReasons = map[byte]string{
	packet.C_OPCODE_ENTER_WORLD:            "登入",
	packet.C_OPCODE_ATTR:                   "確認視窗",
	packet.C_OPCODE_CHAR_RESET:             "角色重置",
	packet.C_OPCODE_ATTACK:                 "攻擊",
	packet.C_OPCODE_FAR_ATTACK:             "遠距攻擊",
	packet.C_OPCODE_DIALOG:                 "NPC 對話",
	packet.C_OPCODE_HACTION:                reasonNpcAction,
	packet.C_OPCODE_HYPERTEXT_INPUT_RESULT: "NPC 製作",
	packet.C_OPCODE_BUY_SELL:               reasonShop,
	packet.C_OPCODE_CHAT:                   "聊天指令",
	packet.C_OPCODE_SAY:                    "聊天指令",
	packet.C_OPCODE_USE_ITEM:               reasonUse,
	packet.C_OPCODE_DESTROY_ITEM:           reasonDestroy,
	packet.C_OPCODE_DROP:                   "丟棄",
	packet.C_OPCODE_GET:                    reasonPickup,
	packet.C_OPCODE_FIX:                    "修理武器",
	packet.C_OPCODE_PERSONAL_SHOP:          "選擇清單",
	packet.C_OPCODE_MAIL:                   "郵件",
	packet.C_OPCODE_USE_SPELL:              "施放魔法",
	packet.C_OPCODE_BUY_SPELL:              "學習魔法",
	packet.C_OPCODE_CREATE_PLEDGE:          "創立血盟",
	packet.C_OPCODE_DEPOSIT:                "城堡存入",
	packet.C_OPCODE_WITHDRAW:               "城堡提領",
	packet.C_OPCODE_ADD_XCHG:               "放入交易欄",
	packet.C_OPCODE_CANCEL_XCHG:            reasonTradeCancel,
	packet.C_OPCODE_GIVE:                   "交給寵物或 NPC",
	packet.C_OPCODE_NPC_ITEM_CONTROL:       "寵物裝備",
	packet.C_OPCODE_THROW:                  reasonFishing,
	packet.C_OPCODE_RESTART:                reasonLeave,
}

func packetReason(opcode byte) string {
	if reason, ok := packetReasons[opcode]; ok {
		return reason
	}
	return fmt.Sprintf("封包 %d", opcode)
}

// ItemFlowSystem 在每個 tick 結束時記錄沒有經過封包處理的背包變動，並定期送出紀錄。Phase 4 (Persist)。
type ItemFlowSystem struct {
	flow    *itemflow.Recorder
	world   *world.State
	players []*world.PlayerInfo // Update 重複使用
	changed []bool              // 對應 players，背包有沒有變動
}

// itemFlowShare 是一份比對幾個人的背包。
const itemFlowShare = 256

func NewItemFlowSystem(flow *itemflow.Recorder, ws *world.State) *ItemFlowSystem {
	return &ItemFlowSystem{flow: flow, world: ws}
}

func (s *ItemFlowSystem) Phase() coresys.Phase { return coresys.PhasePersist }

func (s *ItemFlowSystem) Update(_ time.Duration) {
	// 幾乎所有人的背包都沒變，分給幾個核心找出有變的，再一個一個記錄
	s.world.AllPlayers(func(p *world.PlayerInfo) { s.players = append(s.players, p) })
	s.changed = slices.Grow(s.changed[:0], len(s.players))[:len(s.players)]
	parallel.Do(len(s.players), itemFlowShare, func(_, _, from, to int) {
		for i := from; i < to; i++ {
			s.changed[i] = s.flow.Changed(s.players[i])
		}
	})
	for i, p := range s.players {
		if s.changed[i] {
			s.flow.Record(p, reasonSystem, "")
		}
	}
	clear(s.players) // 不要留著已經離線的人
	s.players = s.players[:0]
	s.flow.Update()
}
