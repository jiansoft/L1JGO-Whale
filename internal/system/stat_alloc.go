package system

import (
	"fmt"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

const (
	maxStatValue int16 = 35 // 每個屬性上限
)

// StatAllocSystem 處理角色屬性配點邏輯。
// 實作 handler.StatAllocManager 介面。
type StatAllocSystem struct {
	deps *handler.Deps
}

// NewStatAllocSystem 建立屬性配點系統。
func NewStatAllocSystem(deps *handler.Deps) *StatAllocSystem {
	return &StatAllocSystem{deps: deps}
}

// AllocStat 分配一個屬性點。回傳是否成功。
func (s *StatAllocSystem) AllocStat(sess *net.Session, player *world.PlayerInfo, statName string) {
	// 檢查可用配點
	if !handler.CanAllocStat(player) {
		return
	}
	// 上限看基礎值：裝備與 buff 加成不能讓玩家少點屬性
	base := handler.BaseStats(player)

	switch statName {
	case "str":
		if base.Str >= maxStatValue {
			handler.SendServerMessage(sess, 481)
			return
		}
		player.Str++
	case "dex":
		if base.Dex >= maxStatValue {
			handler.SendServerMessage(sess, 481)
			return
		}
		player.Dex++
	case "con":
		if base.Con >= maxStatValue {
			handler.SendServerMessage(sess, 481)
			return
		}
		player.Con++
	case "wis":
		if base.Wis >= maxStatValue {
			handler.SendServerMessage(sess, 481)
			return
		}
		player.Wis++
	case "int":
		if base.Intel >= maxStatValue {
			handler.SendServerMessage(sess, 481)
			return
		}
		player.Intel++
	case "cha":
		if base.Cha >= maxStatValue {
			handler.SendServerMessage(sess, 481)
			return
		}
		player.Cha++
	default:
		return
	}

	player.BonusStats++
	player.Dirty = true

	s.deps.Log.Info(fmt.Sprintf("配點完成  角色=%s  屬性=%s  已用配點=%d", player.Name, statName, player.BonusStats))

	handler.SendPlayerStatus(sess, player)
	handler.SendAbilityScores(sess, player)

	// 若還有剩餘配點，再次顯示配點對話框
	if handler.CanAllocStat(player) {
		handler.SendRaiseAttrDialog(sess, player.CharID)
	}
}
