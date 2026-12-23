package handler

import (
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

const (
	noviceFightType     = 6   // S_Fight.TYPE_ENCOUNTER「遭遇的守護」圖示
	msgDisconnected     = 64  // 與世界的連線已中斷。
	tutorQuestID        = 300 // Java L1Quest.QUEST_TUTOR
	tutorLeaveLevel     = 13  // 新手村 13 級強制離開
	shadowLeaveLevel    = 52  // 被遺棄者之地 52 級強制離開
	questStepFinished   = 255
	maxPlayerLevel      = 99
	revivalPotionItemID = 43000
)

// SendNoviceIcon 開關「遭遇的守護」圖示（Java: S_Fight TYPE_ENCOUNTER）。
func SendNoviceIcon(sess *net.Session, on bool) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(0x72)
	w.WriteD(noviceFightType)
	if on {
		w.WriteD(1)
	} else {
		w.WriteD(0)
	}
	sess.Send(w.Bytes())
}

// UpdateNoviceStatus 依等級更新新手保護圖示（Java: checkNoviceType）。只在狀態變化時發封包。
func UpdateNoviceStatus(player *world.PlayerInfo, deps *Deps) {
	if deps.Config == nil || !deps.Config.Gameplay.NoviceProtection {
		return
	}
	novice := int(player.Level) <= deps.Config.Gameplay.NoviceMaxLevel
	if novice == player.Novice {
		return
	}
	player.Novice = novice
	SendNoviceIcon(player.Session, novice)
}

// damageNumbersEnabled 伺服器是否送出浮動傷害數字。
func damageNumbersEnabled(deps *Deps) bool {
	return deps.Config == nil || deps.Config.Gameplay.DamageNumbers
}

// LevelDownExceeded 比歷史最高等級低太多（Java: LevelDownRange，0 = 關閉）。
func LevelDownExceeded(highLevel, level int16, deps *Deps) bool {
	r := 0
	if deps.Config != nil {
		r = deps.Config.Gameplay.LevelDownRange
	}
	return r > 0 && int(highLevel)-int(level) >= r
}

// ApplyLevelRules 等級改變後的規則（Java: L1PcInstance.levelUp / levelDown 結尾）：
// 更新歷史最高等級、新手保護圖示、超過降級容忍範圍斷線，升級時離開低等限定地圖。
func ApplyLevelRules(player *world.PlayerInfo, leveledUp bool, deps *Deps) {
	player.HighLevel = max(player.HighLevel, player.Level)
	UpdateNoviceStatus(player, deps)

	if !leveledUp {
		if LevelDownExceeded(player.HighLevel, player.Level, deps) {
			SendServerMessage(player.Session, msgDisconnected)
			player.Session.CloseAfterFlush() // 讓玩家看得到斷線原因
		}
		return
	}

	if player.Level == maxPlayerLevel && deps.Config != nil && deps.Config.Gameplay.RevivalPotion && deps.ItemCreate != nil {
		if _, ok := deps.ItemCreate.GiveItem(player.Session, player, revivalPotionItemID, 1); ok {
			if info := deps.Items.Get(revivalPotionItemID); info != nil {
				SendServerMessageArgs(player.Session, 403, info.Name) // 獲得%0。
			}
		}
	}

	switch {
	case player.MapID == 2005 || player.MapID == 86: // 新手村
		if player.Level >= tutorLeaveLevel {
			if player.QuestStep(tutorQuestID) != questStepFinished {
				player.SetQuestStep(tutorQuestID, questStepFinished)
			}
			TeleportPlayer(player.Session, player, 33084, 33391, 4, 5, deps) // 銀騎士村
		}
	case player.Level >= shadowLeaveLevel && player.MapID == 777: // 被遺棄者之地（影之神殿）
		TeleportPlayer(player.Session, player, 34043, 32184, 4, 5, deps) // 象牙塔前
	case player.Level >= shadowLeaveLevel && (player.MapID == 778 || player.MapID == 779): // 被遺棄者之地（欲望洞窟）
		TeleportPlayer(player.Session, player, 32608, 33178, 4, 5, deps) // 風木城
	}
}
