package system

// 結婚與離婚：戒指、重新登入後的戒指傳送、離線配偶。

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

const weddingRing = int32(40901)

func TestMarriageRejectsBigamy(t *testing.T) {
	w := newFullWorld(t)
	groom, bride, rival := w.player(t, 1, "甲"), w.player(t, 2, "乙"), w.player(t, 3, "丙")
	for _, p := range []*world.PlayerInfo{groom, bride, rival} {
		give(t, w.deps, p, weddingRing, 1)
	}
	m := NewMarriageSystem(w.deps)

	m.AcceptProposal(bride.Session, bride, groom.CharID, false)
	m.AcceptProposal(bride.Session, bride, 999, true)
	m.AcceptProposal(bride.Session, bride, groom.CharID, true)
	if bride.PartnerID != groom.CharID || groom.PartnerID != bride.CharID {
		t.Fatal("應結婚")
	}
	m.AcceptProposal(rival.Session, rival, groom.CharID, true) // 婚前送出的求婚
	m.AcceptProposal(bride.Session, bride, rival.CharID, true)
	if rival.PartnerID != 0 || groom.PartnerID != bride.CharID || bride.PartnerID != groom.CharID {
		t.Fatalf("重婚 %d %d %d", groom.PartnerID, bride.PartnerID, rival.PartnerID)
	}
	w.drain()
}

func TestRingTeleportAfterRelogin(t *testing.T) {
	w := newFullWorld(t)
	groom, bride := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	ring := give(t, w.deps, groom, weddingRing, 1)
	// 重新登入後只剩資料庫裡的配偶 ID
	groom.PartnerID, bride.PartnerID = bride.CharID, groom.CharID
	bride.X, bride.Y = sweepX+7, sweepY+7

	handler.HandleRingTeleport(groom.Session, groom, ring, w.deps)
	w.drain()
	if groom.X != bride.X || groom.Y != bride.Y {
		t.Fatalf("戒指應傳到配偶身邊 %d,%d", groom.X, groom.Y)
	}
}

func TestDivorceRemovesRingAndUpdatesOfflinePartner(t *testing.T) {
	db := newFlowDB(t)
	w := newFullWorld(t)
	chars, accounts := persist.NewCharacterRepo(db), persist.NewAccountRepo(db)
	w.deps.CharRepo = chars
	ctx := t.Context()
	if _, err := accounts.Create(ctx, "offline", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	partner := &persist.CharacterRow{AccountName: "offline", Name: "離線配偶", Level: 30}
	if err := chars.Create(ctx, partner); err != nil {
		t.Fatal(err)
	}

	p := w.player(t, partner.ID+1, "甲")
	p.PartnerID = partner.ID
	if _, err := db.Pool.Exec(ctx, `UPDATE characters SET partner_id = $1 WHERE id = $2`, p.CharID, partner.ID); err != nil {
		t.Fatal(err)
	}
	give(t, w.deps, p, weddingRing, 1)

	m := NewMarriageSystem(w.deps)
	m.ConfirmDivorce(p.Session, p, false)
	m.ConfirmDivorce(p.Session, p, true)
	w.drain()

	if p.PartnerID != 0 || total(p, weddingRing) != 0 {
		t.Fatalf("配偶 %d 戒指 %d", p.PartnerID, total(p, weddingRing))
	}
	row, err := chars.LoadByName(ctx, "離線配偶")
	if err != nil || row.PartnerID != 0 {
		t.Fatalf("離線配偶仍是已婚 %+v %v", row, err)
	}
}
