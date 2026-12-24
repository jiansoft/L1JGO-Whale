package system

import (
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 晚一步走進畫面、傳送過來或角色重新出現時，都要看到擺攤招牌、釣魚的樣子、隊友血條與城主皇冠。
func TestLateArrivalSeesPlayerState(t *testing.T) {
	const farX = 200 // 畫面外
	chat := []byte("賣藥水")
	for _, tt := range []struct {
		name  string
		mapID int16
		setup func(w *fullWorld, host, guest *world.PlayerInfo)
		want  func(host *world.PlayerInfo) []byte // 空的代表不該多送任何狀態
	}{
		{"擺攤招牌", sweepMap, func(w *fullWorld, host, _ *world.PlayerInfo) {
			potion := give(t, w.deps, host, itemPotion, 5)
			handler.HandleShop(host.Session, reqBytes(byte(0), uint16(1), potion.ObjectID, int32(10), int32(5), uint16(0), string(chat)), w.deps)
		}, func(host *world.PlayerInfo) []byte { return handler.BuildShopAction(host.CharID, nil)[:6] }},
		{"收攤後", sweepMap, func(w *fullWorld, host, _ *world.PlayerInfo) {
			w.deps.PrivShop.SetupShop(host, nil, nil, chat)
			handler.HandleShop(host.Session, reqBytes(byte(1)), w.deps)
		}, nil},
		{"釣魚", 5300, func(w *fullWorld, host, _ *world.PlayerInfo) {
			give(t, w.deps, host, 47103, 5)
			handler.HandleFishingPole(host.Session, host, &world.InvItem{ItemID: 41293}, w.deps)
		}, func(host *world.PlayerInfo) []byte {
			return handler.BuildFishingAction(host, host.FishX, host.FishY)
		}},
		{"釣到一半被傳到別的地圖", sweepMap, func(_ *fullWorld, host, _ *world.PlayerInfo) { host.Fishing = true }, nil},
		{"隊友血條", sweepMap, func(w *fullWorld, host, guest *world.PlayerInfo) {
			w.deps.World.Parties.CreateParty(host.CharID, guest.CharID, 0)
			host.HP, host.MaxHP = 30, 100
		}, func(host *world.PlayerInfo) []byte { return handler.BuildHpMeter(host.CharID, 30) }},
		{"別隊的人", sweepMap, func(w *fullWorld, host, _ *world.PlayerInfo) {
			w.deps.World.Parties.CreateParty(host.CharID, 99, 0)
		}, nil},
		{"城主皇冠", sweepMap, func(w *fullWorld, host, _ *world.PlayerInfo) { ownCastle(w, host, host.CharID) },
			func(host *world.PlayerInfo) []byte { return handler.BuildCastleMaster(3, host.CharID) }},
		{"城主血盟的一般君主", sweepMap, func(w *fullWorld, host, _ *world.PlayerInfo) { ownCastle(w, host, 99) }, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newFullWorld(t)
			host, guest := w.player(t, 1, "主人"), w.player(t, 2, "晚到的人")
			host.Known, guest.Known = world.NewKnownEntities(), world.NewKnownEntities()
			x, y := host.X, host.Y
			away := func() { w.deps.World.UpdatePosition(guest.SessionID, x+farX, y, tt.mapID, 0) }
			w.deps.World.UpdatePosition(host.SessionID, x, y, tt.mapID, 0)
			away()
			sight := NewVisibilitySystem(w.deps.World, w.deps)
			look := func() [][]byte {
				w.drain()
				sight.Update(0)
				sight.Update(0)
				return drainSkillTestPackets(guest.Session)
			}
			look()
			tt.setup(w, host, guest)

			check := func(how string, got [][]byte) {
				t.Helper()
				if !hasPacket(got, []byte{packet.S_OPCODE_PUT_OBJECT}) {
					t.Fatalf("%s：看不到人", how)
				}
				if tt.want != nil {
					if !hasPacket(got, tt.want(host)) {
						t.Errorf("%s：沒有補送狀態", how)
					}
					return
				}
				for _, op := range []byte{packet.S_OPCODE_ACTION, packet.S_OPCODE_HP_METER, packet.S_OPCODE_CASTLEMASTER} {
					if slices.ContainsFunc(got, func(pk []byte) bool { return pk[0] == op }) {
						t.Errorf("%s：不該送出 %d", how, op)
					}
				}
			}

			w.deps.World.UpdatePosition(guest.SessionID, x+2, y, tt.mapID, 0)
			check("走進畫面", look())

			away()
			look()
			handler.TeleportPlayer(guest.Session, guest, x+2, y, tt.mapID, 0, w.deps)
			check("傳送過來", drainSkillTestPackets(guest.Session))
		})
	}
}

// ownCastle 讓玩家的血盟擁有 3 號城堡。
func ownCastle(w *fullWorld, p *world.PlayerInfo, leaderID int32) {
	p.ClassType, p.ClanID = 0, 10
	w.deps.World.Clans.AddClan(&world.ClanInfo{ClanID: 10, ClanName: "城盟", LeaderID: leaderID, HasCastle: 3, Members: map[int32]*world.ClanMember{}})
}

// 城堡易主時，旁邊的人立刻看到舊城主的皇冠消失、新城主戴上皇冠；盟主不在線上時沒有影響。
func TestCrownFollowsCastleOwner(t *testing.T) {
	s := newSiege(t)
	guest := s.player(t, 3, "路人")
	s.drain()
	s.castle.TransferCastle(1, s.red.ClanID)
	got := drainSkillTestPackets(guest.Session)
	if !hasPacket(got, handler.BuildCastleMaster(0, s.keeper.CharID)) || !hasPacket(got, handler.BuildCastleMaster(1, s.attacker.CharID)) {
		t.Fatal("旁人應看到皇冠換人")
	}
	if !hasPacket(drainSkillTestPackets(s.attacker.Session), handler.BuildCastleMaster(1, s.attacker.CharID)) {
		t.Fatal("新城主自己也要看到皇冠")
	}

	s.red.LeaderID, s.keeper.ClassType = 999, 1
	s.drain()
	s.castle.TransferCastle(1, s.blue.ClanID)
	if len(drainSkillTestPackets(guest.Session)) != 0 {
		t.Fatal("盟主不在線上或不是王族時沒有皇冠")
	}
}
