package handler

import (
	"testing"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 登入時依血盟狀態給推薦血盟的提示。
func TestClanHint(t *testing.T) {
	const clanID, charID = int32(7), int32(1)
	listed := map[string]*persist.ClanListing{"王國": {}}
	applies := map[int32][]*persist.ClanApply{clanID: {{ClanID: clanID, PCObjID: charID}}}
	for name, c := range map[string]struct {
		clan     int32
		rank     int16
		class    int16
		listings map[string]*persist.ClanListing
		applies  map[int32][]*persist.ClanApply
		want     uint16
	}{
		"王族沒有血盟":    {class: 0, want: 3247},
		"沒有血盟":      {class: 1, want: 3245},
		"沒有血盟但申請過":  {class: 1, applies: applies},
		"幹部，還沒登錄推薦": {clan: clanID, rank: world.ClanRankPrince, want: 3246},
		"幹部，有人申請":   {clan: clanID, rank: world.ClanRankPrince, listings: listed, applies: applies, want: 3248},
		"幹部，沒人申請":   {clan: clanID, rank: world.ClanRankPrince, listings: listed},
		"一般盟員":      {clan: clanID, rank: world.ClanRankPublic, listings: listed, applies: applies},
		"血盟不存在":     {clan: 99, rank: world.ClanRankPrince},
	} {
		t.Run(name, func(t *testing.T) {
			sess := builderSession(t, 1)
			m := NewClanMatchingManager(nil, zap.NewNop())
			if c.listings != nil {
				m.listings = c.listings
			}
			if c.applies != nil {
				m.applies = c.applies
			}
			deps := &Deps{World: world.NewState(), Log: zap.NewNop(), ClanMatching: m}
			deps.World.Clans.AddClan(&world.ClanInfo{ClanID: clanID, ClanName: "王國", Members: map[int32]*world.ClanMember{}})
			p := &world.PlayerInfo{CharID: charID, Session: sess, ClanID: c.clan, ClanRank: c.rank, ClassType: c.class}

			sendClanHint(sess, p, deps)
			sess.FlushOutput()
			var got uint16
			if b := sess.OutQueue.Pop(); b != nil {
				if b[0] != packet.S_OPCODE_MESSAGE_CODE {
					t.Fatalf("收到 % x", b)
				}
				got = uint16(b[1]) | uint16(b[2])<<8
			} else {
			}
			if got != c.want {
				t.Fatalf("訊息=%d，預期 %d", got, c.want)
			}
		})
	}
}
