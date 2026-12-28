package handler

import (
	"testing"

	"github.com/l1jgo/server/internal/config"
	gonet "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// soloDeps 只有世界、道具表與公式，其餘系統都沒接上；回傳站在地圖 4 的一個玩家。
func soloDeps(t *testing.T) (*Deps, *world.PlayerInfo, *gonet.Session) {
	t.Helper()
	deps := &Deps{
		World: world.NewState(), Items: mustLoadGMItemCommandItems(t), Config: &config.Config{}, Log: zap.NewNop(),
		Scripting: scripting.NewEngine(zap.NewNop()),
	}
	return deps, joinWorld(t, deps, 1, "甲"), deps.World.GetByCharID(1).Session
}

// joinWorld 在 soloDeps 的玩家旁邊再加一個人。
func joinWorld(t *testing.T, deps *Deps, id int32, name string) *world.PlayerInfo {
	t.Helper()
	p := &world.PlayerInfo{
		SessionID: uint64(id), Session: builderSession(t, uint64(id)), CharID: id, Name: name, Level: 50, HP: 50, MaxHP: 100, MP: 5, MaxMP: 10,
		X: 33000 + id, Y: 33000, MapID: 4, Known: world.NewKnownEntities(), Inv: world.NewInventory(),
	}
	deps.World.AddPlayer(p)
	return p
}

// wire 把參數依型別寫成客戶端封包。
func wire(values ...any) *packet.Reader {
	w := packet.NewWriterWithOpcode(0)
	for _, v := range values {
		switch v := v.(type) {
		case byte:
			w.WriteC(v)
		case uint16:
			w.WriteH(v)
		case int32:
			w.WriteD(v)
		case string:
			w.WriteS(v)
		}
	}
	return packet.NewReader(w.RawBytes())
}

// 伺服器沒接上某個系統時，對應的封包安靜略過，不能當掉。
func TestAbsentSystemsAreIgnored(t *testing.T) {
	type call = func(d *Deps, p *world.PlayerInfo, s *gonet.Session)
	refuse := func(f func(d *Deps, p *world.PlayerInfo, s *gonet.Session) bool) call {
		return func(d *Deps, p *world.PlayerInfo, s *gonet.Session) {
			if f(d, p, s) {
				t.Error("沒有這個系統卻回報已處理")
			}
		}
	}
	npc := &world.NpcInfo{ID: 900, NpcID: 80028, MapID: 4, X: 33000, Y: 33000}
	for name, run := range map[string]call{
		"稅率": func(d *Deps, _ *world.PlayerInfo, s *gonet.Session) { HandleTaxRate(s, wire(int32(1), byte(10)), d) },
		"存入寶庫": func(d *Deps, _ *world.PlayerInfo, s *gonet.Session) {
			HandleCastleDeposit(s, wire(int32(1), int32(5)), d)
		},
		"領出寶庫": func(d *Deps, _ *world.PlayerInfo, s *gonet.Session) {
			HandleCastleWithdraw(s, wire(int32(1), int32(5)), d)
		},
		"宣戰": func(d *Deps, _ *world.PlayerInfo, s *gonet.Session) { HandleWar(s, wire(byte(0), "敵盟"), d) },
		"攻城時間": func(d *Deps, _ *world.PlayerInfo, s *gonet.Session) {
			handleAskWarTime(s, &world.NpcInfo{NpcID: 60514}, d)
		},
		"開城門":  func(d *Deps, p *world.PlayerInfo, _ *gonet.Session) { handleCastleGate(p, npc, true, d) },
		"拍賣告示": func(d *Deps, _ *world.PlayerInfo, s *gonet.Session) { handleAuctionTalk(s, 900, 33421, 32823, d) },
		"拍賣選單": refuse(func(d *Deps, p *world.PlayerInfo, s *gonet.Session) bool {
			return handleAuctionAction(s, p, 900, "select,1", d)
		}),
		"出價": func(d *Deps, p *world.PlayerInfo, s *gonet.Session) {
			p.PendingAuctionHouseID = 7
			HandleAuctionBid(s, wire(int32(1), int32(100), byte(0), ""), p, d)
		},
		"售屋": func(d *Deps, p *world.PlayerInfo, s *gonet.Session) {
			p.PendingSellHouseID = 7
			HandleSellHouseAmount(s, wire(int32(1), int32(100_000), byte(0), ""), p, d)
		},
		"管家對話": func(d *Deps, p *world.PlayerInfo, s *gonet.Session) { handleHousekeeperTalk(s, p, 900, 50527, d) },
		"管家選單": refuse(func(d *Deps, p *world.PlayerInfo, s *gonet.Session) bool {
			return handleHousekeeperAction(s, p, 900, 50527, "name", d)
		}),
		"小屋改名": func(d *Deps, p *world.PlayerInfo, s *gonet.Session) { HandleHouseRename(s, p, 7, "新家", d) },
		"組隊":   func(d *Deps, _ *world.PlayerInfo, s *gonet.Session) { HandleInviteParty(s, wire(byte(0), int32(2)), d) },
		"隊伍選單": func(d *Deps, _ *world.PlayerInfo, s *gonet.Session) { HandlePartyControl(s, wire(byte(0)), d) },
		"信件":   func(d *Deps, _ *world.PlayerInfo, s *gonet.Session) { HandleMail(s, wire(byte(0)), d) },
		"重新開始": func(d *Deps, p *world.PlayerInfo, s *gonet.Session) { p.Dead = true; HandleRestart(s, wire(), d) },
		"能力重置": func(d *Deps, p *world.PlayerInfo, s *gonet.Session) {
			p.InCharReset = true
			HandleCharReset(s, wire(byte(1)), d)
		},
		"排行榜": func(d *Deps, p *world.PlayerInfo, s *gonet.Session) { handleRankingNpcTalk(s, p, 900, npc, d) },
		"排行榜選單": refuse(func(d *Deps, p *world.PlayerInfo, s *gonet.Session) bool {
			return handleRankingNpcAction(s, p, 900, npc, "0", d)
		}),
		"召喚戒指": func(d *Deps, p *world.PlayerInfo, s *gonet.Session) { HandleSummonRingSelection(s, p, "7", d) },
		"變形卷軸": func(d *Deps, p *world.PlayerInfo, s *gonet.Session) {
			handlePolyScroll(s, wire("wolf"), p, &world.InvItem{}, d)
		},
		"變形選單": func(d *Deps, _ *world.PlayerInfo, s *gonet.Session) {
			HandleHypertextInputResult(s, wire(int32(1), "wolf"), d)
		},
		"任務對話": refuse(func(d *Deps, p *world.PlayerInfo, s *gonet.Session) bool {
			return handleQuestNpcTalk(s, p, 900, 70000, d)
		}),
		"任務選單": refuse(func(d *Deps, p *world.PlayerInfo, s *gonet.Session) bool {
			return handleQuestNpcAction(s, p, 900, 70000, "a", d)
		}),
		"倉庫": func(d *Deps, _ *world.PlayerInfo, s *gonet.Session) { HandleWarehouseResult(s, wire(), 2, 0, d) },
		"擺攤": func(d *Deps, p *world.PlayerInfo, s *gonet.Session) {
			openPrivateShop(s, wire(uint16(0), uint16(0)), p, d)
		},
		"製作清單": func(d *Deps, p *world.PlayerInfo, s *gonet.Session) { handleRequestCraft(s, p, npc, d) },
		"製作預覽": func(d *Deps, p *world.PlayerInfo, s *gonet.Session) {
			p.PendingCraftKey = "A"
			SendCraftTradeItems(s, p, d)
		},
		"全部魔法":   func(d *Deps, p *world.PlayerInfo, s *gonet.Session) { sendAllSpells(s, p, d) },
		"登入的效果":  func(d *Deps, p *world.PlayerInfo, _ *gonet.Session) { loadAndRestoreBuffs(p, d, nil) },
		"沒有連線的人": func(*Deps, *world.PlayerInfo, *gonet.Session) { SendDynamicHypertext(nil, 900, "內容") },
		"廣播": func(*Deps, *world.PlayerInfo, *gonet.Session) {
			BroadcastToVisiblePlayers(nil, 1, 1, 4, 0, 0, []byte{1})
		},
	} {
		t.Run(name, func(t *testing.T) {
			deps, p, sess := soloDeps(t)
			run(deps, p, sess)
			if out := sent(sess); len(out) != 0 {
				t.Errorf("送出 %d 個封包，應該沒有", len(out))
			}
		})
	}
}

// 找不到人的連線不處理倉庫。
func TestWarehouseNeedsPlayer(t *testing.T) {
	deps, _, _ := soloDeps(t)
	stranger := builderSession(t, 99)
	HandleWarehouseResult(stranger, wire(), 2, 0, deps)
	if len(sent(stranger)) != 0 {
		t.Error("不在世界裡的人收到倉庫回應")
	}
}

func TestResultTypeToWhType(t *testing.T) {
	for in, want := range map[byte]struct {
		kind    int16
		deposit bool
	}{
		2: {WhTypePersonal, true}, 3: {WhTypePersonal, false}, 4: {WhTypeClan, true}, 5: {WhTypeClan, false},
		8: {WhTypeElf, true}, 9: {WhTypeElf, false}, 17: {WhTypeCharacter, true}, 18: {WhTypeCharacter, false},
	} {
		if kind, deposit, ok := ResultTypeToWhType(in); !ok || kind != want.kind || deposit != want.deposit {
			t.Errorf("%d → %d %v %v", in, kind, deposit, ok)
		}
	}
	if _, _, ok := ResultTypeToWhType(1); ok {
		t.Error("1 是賣給商店，不是倉庫")
	}
}
