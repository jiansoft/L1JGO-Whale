package system

import (
	"fmt"
	"slices"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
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
)

// packetReasons 是處理完各種封包後，背包有變動時的預設原因。
var packetReasons = map[byte]string{
	packet.C_OPCODE_ENTER_WORLD:            "登入",
	packet.C_OPCODE_ATTR:                   "確認視窗",
	packet.C_OPCODE_CHAR_RESET:             "角色重置",
	packet.C_OPCODE_ATTACK:                 "攻擊",
	packet.C_OPCODE_FAR_ATTACK:             "遠距攻擊",
	packet.C_OPCODE_DIALOG:                 "NPC 對話",
	packet.C_OPCODE_HACTION:                "NPC 動作",
	packet.C_OPCODE_HYPERTEXT_INPUT_RESULT: "NPC 製作",
	packet.C_OPCODE_BUY_SELL:               "商店買賣",
	packet.C_OPCODE_CHAT:                   "聊天指令",
	packet.C_OPCODE_SAY:                    "聊天指令",
	packet.C_OPCODE_USE_ITEM:               "使用道具",
	packet.C_OPCODE_DESTROY_ITEM:           "刪除道具",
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

// ItemFlowSystem 在每個 tick 結束時記錄沒有經過封包處理的背包變動，並定期送出紀錄。Phase 5 (Persist)。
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
