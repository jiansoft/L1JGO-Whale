package system

import (
	"context"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// MarriageSystem 處理結婚/離婚邏輯。
// 實作 handler.MarriageManager 介面。
type MarriageSystem struct {
	deps *handler.Deps
}

// NewMarriageSystem 建立結婚系統。
func NewMarriageSystem(deps *handler.Deps) *MarriageSystem {
	return &MarriageSystem{deps: deps}
}

// AcceptProposal 處理求婚接受。
func (s *MarriageSystem) AcceptProposal(sess *net.Session, player *world.PlayerInfo, proposerID int32, accepted bool) {
	proposer := s.deps.World.GetByCharID(proposerID)

	if !accepted {
		if proposer != nil {
			handler.SendServerMessageStr(proposer.Session, 656, player.Name) // "%0 拒絕你(妳)的求婚"
		}
		return
	}

	if proposer == nil {
		return
	}

	// 求婚視窗開著時雙方可能已另外結婚
	if player.PartnerID != 0 || proposer.PartnerID != 0 {
		handler.SendServerMessage(sess, 658) // "你(妳)的對象已經結婚了"
		return
	}
	playerRingID := handler.FindRingID(player)
	proposerRingID := handler.FindRingID(proposer)
	if playerRingID == 0 || proposerRingID == 0 {
		return
	}

	// 設定雙方結婚狀態
	player.PartnerID = proposer.CharID
	player.MarriageRingID = playerRingID
	proposer.PartnerID = player.CharID
	proposer.MarriageRingID = proposerRingID

	// 通知雙方
	handler.SendServerMessage(sess, 790)
	handler.SendServerMessageStr(sess, 655, proposer.Name)
	handler.SendServerMessage(proposer.Session, 790)
	handler.SendServerMessageStr(proposer.Session, 655, player.Name)

	player.Dirty = true
	proposer.Dirty = true
}

// ConfirmDivorce 處理離婚確認。
func (s *MarriageSystem) ConfirmDivorce(sess *net.Session, player *world.PlayerInfo, accepted bool) {
	if !accepted || player.PartnerID == 0 {
		return
	}

	// 處理配偶（線上）
	partnerID := player.PartnerID
	partner := s.deps.World.GetByCharID(partnerID)
	if partner != nil {
		partner.PartnerID = 0
		partner.MarriageRingID = 0
		partner.Dirty = true
		handler.SendServerMessage(partner.Session, 662) // "你(妳)目前未婚"
	} else if s.deps.CharRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		err := s.deps.CharRepo.ClearPartner(ctx, partnerID, player.CharID)
		cancel()
		if err != nil {
			s.deps.Log.Error("解除離線配偶婚姻失敗", zap.Int32("charID", partnerID), zap.Error(err))
			return
		}
	}

	// 移除發起人的結婚戒指
	// MarriageRingID 只存在記憶體，重新登入後改收走身上任一只結婚戒指
	ringID := player.MarriageRingID
	if ringID == 0 && player.Inv != nil {
		ringID = handler.FindRingID(player)
	}
	if ringID != 0 && player.Inv != nil {
		for _, item := range player.Inv.Items {
			if item.ItemID == ringID {
				player.Inv.RemoveItem(item.ObjectID, 1)
				handler.SendRemoveInventoryItem(sess, item.ObjectID)
				break
			}
		}
	}

	player.PartnerID = 0
	player.MarriageRingID = 0
	player.Dirty = true
	handler.SendServerMessage(sess, 662) // "你(妳)目前未婚"
}
