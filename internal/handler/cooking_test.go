package handler

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	gonet "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

type cookingNpcServiceStub struct {
	consumedObjectID int32
	consumedCount    int32
	consumed         []int32 // 每次消耗的 objectID
	fail             bool
	remove           bool // 是否真的從背包扣除
}

func (s *cookingNpcServiceStub) NpcFullHeal(*gonet.Session, *world.PlayerInfo, int32) {}
func (s *cookingNpcServiceStub) NpcWeaponEnchant(*gonet.Session, *world.PlayerInfo)   {}
func (s *cookingNpcServiceStub) NpcArmorEnchant(*gonet.Session, *world.PlayerInfo)    {}
func (s *cookingNpcServiceStub) NpcPoly(*gonet.Session, *world.PlayerInfo, int32)     {}
func (s *cookingNpcServiceStub) NpcTeleportWithCost(*gonet.Session, *world.PlayerInfo, *data.TeleportDest, int32) {
}
func (s *cookingNpcServiceStub) NpcUpgrade(*gonet.Session, *world.PlayerInfo, *data.ItemUpgrade) {}
func (s *cookingNpcServiceStub) ConsumeAdena(*gonet.Session, *world.PlayerInfo, int32) bool {
	return true
}
func (s *cookingNpcServiceStub) RepairWeapon(*gonet.Session, *world.PlayerInfo, *world.InvItem, int32) bool {
	return true
}
func (s *cookingNpcServiceStub) ConsumeItem(_ *gonet.Session, p *world.PlayerInfo, objectID int32, count int32) bool {
	if s.fail {
		return false
	}
	s.consumedObjectID, s.consumedCount = objectID, count
	s.consumed = append(s.consumed, objectID)
	if s.remove {
		p.Inv.RemoveItem(objectID, count)
	}
	return true
}
func (s *cookingNpcServiceStub) Refine(*gonet.Session, *world.PlayerInfo, []RefineInput, int32, int32) bool {
	return true
}
func (s *cookingNpcServiceStub) FireSmithCraft(*gonet.Session, *world.PlayerInfo, *data.FireSmithRecipe, int32, int32) {
}

type cookingItemCreateStub struct {
	given []int32
}

func (s *cookingItemCreateStub) GiveItem(_ *gonet.Session, _ *world.PlayerInfo, itemID, count int32) (*world.InvItem, bool) {
	s.given = append(s.given, itemID)
	return &world.InvItem{ItemID: itemID, Count: count}, true
}

func cookingPackets(sess *gonet.Session) (msgs []uint16, effects []int32, menu []byte) {
	for _, pk := range drainHandlerTestPackets(sess) {
		switch pk[0] {
		case packet.S_OPCODE_MESSAGE_CODE:
			msgs = append(msgs, uint16(pk[1])|uint16(pk[2])<<8)
		case packet.S_OPCODE_EFFECT:
			effects = append(effects, int32(pk[5])|int32(pk[6])<<8)
		case packet.S_OPCODE_EVENT:
			if pk[1] == cookWindowSubKey {
				menu = pk[:8]
			}
		}
	}
	return
}

func cookReq(status, no byte) *packet.Reader {
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_USE_ITEM)
	w.WriteC(status)
	w.WriteC(no)
	r := packet.NewReader(w.RawBytes())
	return r
}

// 料理照 Java makeCooking：要營火、不能過重、3 秒內不能連做、材料齊全（多種各扣 1）、90/5/5 機率。
func TestMakeCookingLikeJava(t *testing.T) {
	ws := world.NewState()
	sess := newHandlerTestSession(t, 1)
	p := &world.PlayerInfo{SessionID: sess.ID, Session: sess, CharID: 1, Name: "廚師", X: 33000, Y: 33000, MapID: 4,
		Str: 18, Con: 18, Inv: world.NewInventory(), Known: world.NewKnownEntities()}
	ws.AddPlayer(p)
	npcSvc, items := &cookingNpcServiceStub{remove: true}, &cookingItemCreateStub{}
	deps := &Deps{World: ws, NpcSvc: npcSvc, ItemCreate: items, Log: zap.NewNop()}
	book := p.Inv.AddItem(41256, 1, "料理書", 0, 0, false, 1)
	cook := func(no byte) ([]uint16, []int32) {
		p.RemoveBuff(cookingNowSkill)
		HandleCookingBook(sess, cookReq(1, no), p, book, deps)
		msgs, effects, _ := cookingPackets(sess)
		return msgs, effects
	}

	// 開啟選單：Lv2 料理書 → level 1
	HandleCookingBook(sess, cookReq(0, 0), p, book, deps)
	if _, _, menu := cookingPackets(sess); len(menu) != 8 || menu[7] != 1 || menu[2] != 0xdb {
		t.Fatalf("料理選單封包=%v", menu)
	}

	if msgs, _ := cook(4); len(msgs) != 1 || msgs[0] != msgNeedCampfire {
		t.Fatalf("沒有營火：%v", msgs)
	}
	wood := p.Inv.AddItem(campfireItemID, 2, "薪", 0, 0, true, 1)
	p.Heading = 2
	UseCampfire(sess, p, wood, deps)
	fires := ws.GetNearbyGroundEffectsInShow(p.X, p.Y, p.MapID, 0)
	if len(fires) != 1 || fires[0].X != p.X+1 || fires[0].GfxID != campfireGfxID || fires[0].TicksLeft != campfireTicks {
		t.Fatalf("營火=%+v", fires)
	}
	UseCampfire(sess, p, wood, deps)
	if msgs, _, _ := cookingPackets(sess); len(ws.GroundEffectList()) != 1 || msgs[len(msgs)-1] != msgCampfireExists {
		t.Fatal("附近已有營火不可再生成")
	}

	// 水果沙拉需要三種材料：少一種就不足，且不扣任何材料
	npcSvc.consumed = nil
	p.Inv.AddItem(40062, 5, "a", 0, 0, true, 1)
	p.Inv.AddItem(40069, 5, "b", 0, 0, true, 1)
	if msgs, _ := cook(4); msgs[0] != msgCookNoMaterial || len(npcSvc.consumed) != 0 {
		t.Fatalf("材料不足：%v 扣了 %v", msgs, npcSvc.consumed)
	}
	p.Inv.AddItem(40064, 5, "c", 0, 0, true, 1)
	results := map[int32]int{}
	fails := 0
	for range 200 {
		before := len(items.given)
		msgs, _ := cook(4)
		if len(items.given) > before {
			results[items.given[len(items.given)-1]]++
		} else if len(msgs) > 0 && msgs[0] == msgCookFailed {
			fails++
		}
		if p.Inv.FindByItemID(40064) == nil {
			p.Inv.AddItem(40062, 5, "a", 0, 0, true, 1)
			p.Inv.AddItem(40069, 5, "b", 0, 0, true, 1)
			p.Inv.AddItem(40064, 5, "c", 0, 0, true, 1)
		}
	}
	if len(npcSvc.consumed) != 600 || results[41281] < 150 || results[41289] == 0 || fails == 0 || results[41281]+results[41289]+fails != 200 {
		t.Fatalf("扣料=%d 結果=%v 失敗=%d", len(npcSvc.consumed), results, fails)
	}

	// 製作中 3 秒內再按無效
	before := len(npcSvc.consumed)
	p.AddBuff(&world.ActiveBuff{SkillID: cookingNowSkill, TicksLeft: 5})
	HandleCookingBook(sess, cookReq(1, 4), p, book, deps)
	if len(npcSvc.consumed) != before {
		t.Fatal("製作中不可再做")
	}

	// 過重
	p.Inv.AddItem(40308, 1, "重物", 0, world.PlayerMaxWeight(p)*1000, true, 1)
	if msgs, _ := cook(4); msgs[0] != msgCookTooHeavy {
		t.Fatalf("過重：%v", msgs)
	}

	// 編號超出、系統未啟用、扣料失敗都不給成品
	given := len(items.given)
	cook(99)
	HandleCookingBook(sess, cookReq(1, 255), p, book, deps)
	if len(items.given) != given {
		t.Fatal("無效料理編號不可產出")
	}
	ws.RemoveGroundEffect(fires[0].ID)
	deps.NpcSvc = nil
	UseCampfire(sess, p, wood, deps)
	deps.NpcSvc = npcSvc
	npcSvc.fail = true
	UseCampfire(sess, p, wood, deps)
	if len(ws.GroundEffectList()) != 0 {
		t.Fatal("未啟用或扣料失敗時不可生成營火")
	}
	if len(cookingRecipes) != 24 {
		t.Fatalf("料理數=%d", len(cookingRecipes))
	}
}
