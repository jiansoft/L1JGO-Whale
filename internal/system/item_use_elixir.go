package system

import (
	"fmt"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// ---------- 萬能藥（Elixir） ----------

const (
	maxElixirStat  int16 = 45 // 單項屬性上限（Java: ConfigAlt.POWERMEDICINE 預設 45）
	maxElixirUsage int16 = 20 // 萬能藥總使用次數上限（Java: ConfigAlt.MEDICINE 預設 20）
)

// revivalPotionID 返生藥水：等級回到 1（Java: C_ItemUSe itemId 43000）。
const revivalPotionID = 43000

// useRevivalPotion 經驗歸 1、等級回到 1、加點次數歸零；HP/MP 上限與能力值保留（Java 只重設等級）。
// 歷史最高等級一併重設，避免開啟 level_down_range 時轉生後無法登入。
func (s *ItemUseSystem) useRevivalPotion(sess *net.Session, player *world.PlayerInfo) bool {
	player.Exp = 1
	player.Level = 1
	player.HighLevel = 1
	player.BonusStats = 0
	player.ExpRes = 0
	player.Dirty = true
	s.BroadcastEffect(sess, player, 191)
	handler.SendExpUpdate(sess, player.Level, player.Exp)
	handler.SendPlayerStatus(sess, player)
	handler.SendServerMessage(sess, 822)
	handler.UpdateNoviceStatus(player, s.deps)
	s.deps.Log.Info(fmt.Sprintf("返生藥水  角色=%s", player.Name))
	return true
}

// elixirStatField 回傳萬能藥 itemID 對應的屬性指標取得函式。
// 非萬能藥時回傳 nil。
func elixirStatField(itemID int32) func(*world.PlayerInfo) *int16 {
	switch itemID {
	case 40033:
		return func(p *world.PlayerInfo) *int16 { return &p.Str }
	case 40034:
		return func(p *world.PlayerInfo) *int16 { return &p.Con }
	case 40035:
		return func(p *world.PlayerInfo) *int16 { return &p.Dex }
	case 40036:
		return func(p *world.PlayerInfo) *int16 { return &p.Intel }
	case 40037:
		return func(p *world.PlayerInfo) *int16 { return &p.Wis }
	case 40038:
		return func(p *world.PlayerInfo) *int16 { return &p.Cha }
	default:
		return nil
	}
}

// useElixir 使用萬能藥：永久 +1 對應屬性。
func (s *ItemUseSystem) useElixir(sess *net.Session, player *world.PlayerInfo, itemID int32, stat *int16) bool {
	// 屬性已達上限
	if *stat >= maxElixirStat {
		handler.SendServerMessage(sess, 79) // 沒有任何事情發生
		return false
	}
	// 使用次數上限
	if player.ElixirStats >= maxElixirUsage {
		handler.SendServerMessage(sess, 79)
		return false
	}

	*stat++
	player.ElixirStats++
	player.Dirty = true

	handler.SendPlayerStatus(sess, player)
	handler.SendAbilityScores(sess, player)

	s.deps.Log.Info(fmt.Sprintf("萬能藥使用  角色=%s  物品=%d  已用=%d/%d",
		player.Name, itemID, player.ElixirStats, maxElixirUsage))

	return true
}
