package handler_test

// 封包掃描：經由正式的 registry 對每個遊戲中 opcode 送出固定種子產生的封包。
// 欄位值取自場上真實存在的物件編號，讓封包能走進各分支；
// 檢查處理器不會 panic，背包內容保持合法。

import (
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

// 切換角色、登出類的 opcode 另有專屬流程測試。
var sweepSkipOpcodes = map[byte]bool{
	packet.C_OPCODE_REQUEST_ROLL: true,
}

type packetGen struct {
	r       *rand.Rand
	ids     []int32
	strings []string
}

func (g *packetGen) id() int32 { return g.ids[g.r.IntN(len(g.ids))] }

func (g *packetGen) payload(opcode byte) []byte {
	w := packet.NewWriterWithOpcode(opcode)
	// 第一個欄位多半是子指令代號
	if g.r.IntN(2) == 0 {
		w.WriteC(byte(g.r.IntN(16)))
	}
	for range g.r.IntN(8) {
		switch g.r.IntN(6) {
		case 0:
			w.WriteC(byte(g.r.IntN(12)))
		case 1:
			w.WriteH(uint16(g.r.IntN(20)))
		case 2, 3:
			w.WriteD(g.id())
		case 4:
			w.WriteS(g.strings[g.r.IntN(len(g.strings))])
		case 5: // 座標
			w.WriteH(uint16(32998 + g.r.IntN(5)))
		}
	}
	return w.RawBytes()
}

func checkBag(t *testing.T, label string, p *world.PlayerInfo) {
	t.Helper()
	seen := map[int32]bool{}
	for _, it := range p.Inv.Items {
		if it.Count <= 0 || int64(it.Count) > int64(world.MaxStackCount) {
			t.Fatalf("%s：道具 %d 數量 %d", label, it.ItemID, it.Count)
		}
		if seen[it.ObjectID] {
			t.Fatalf("%s：道具物件編號 %d 重複", label, it.ObjectID)
		}
		seen[it.ObjectID] = true
	}
}

func TestPacketSweep(t *testing.T) {
	deps := newServerDeps(t)
	core, logs := observer.New(zap.ErrorLevel)
	reg := packet.NewRegistry(zap.New(core))
	handler.RegisterAll(reg, deps)

	p, sess := newPlayer(t, deps, 1, "甲")
	other, otherSess := newPlayer(t, deps, 2, "乙")
	p.X, p.Y, other.X, other.Y = 33000, 33000, 33001, 33000

	g := &packetGen{r: rand.New(rand.NewPCG(1, 2))}
	g.strings = append(npcActions(t), "甲", "乙", "不存在", strings.Repeat("長", 40), "1234", ".help")

	var npcIDs []int32
	for id := range specialNpcs(t) {
		if tmpl := deps.Npcs.Get(id); tmpl != nil && tmpl.Impl != "L1Monster" {
			npcIDs = append(npcIDs, id)
		}
	}
	slices.Sort(npcIDs)

	const npcObj = int32(5000)
	items := []int32{world.AdenaItemID, 40010, 40012, 40018, 40088, 40100, 40126, 40308, 40314, 41160, 1, 35, 20010, 20028, 140074, 40317}
	base := *p
	reset := func() {
		*p = base
		p.Inv, p.Known = world.NewInventory(), world.NewKnownEntities()
		p.Level, p.HP, p.MaxHP, p.MP, p.MaxMP = 60, 500, 500, 500, 500
		p.Str, p.Dex, p.Con, p.Wis, p.Intel, p.Cha = 18, 18, 18, 18, 18, 18
		p.ClassType = int16(g.r.IntN(7))
		if deps.World.GetByCharID(p.CharID) == nil {
			deps.World.AddPlayer(p)
		}
		g.ids = []int32{0, 1, 2, 3, 4, 5, 8, 10, 100, 1000, -1, math.MaxInt32, npcObj, npcObj, p.CharID, other.CharID}
		for _, id := range items {
			if deps.Items.Get(id) == nil {
				continue
			}
			n := int32(1)
			if deps.Items.Get(id).Stackable {
				n = 1000
			}
			it := give(t, deps, p, id, n)
			g.ids = append(g.ids, it.ObjectID, it.ObjectID)
		}
		p.Inv.FindByItemID(world.AdenaItemID).Count = 10_000_000
	}

	round := 0
	for opcode := range 256 {
		op := byte(opcode)
		if sweepSkipOpcodes[op] {
			continue
		}
		// 未註冊或不允許在遊戲中使用的 opcode 略過
		if reg.Dispatch(sess, packet.StateInWorld, []byte{op}) != nil && logs.FilterMessage("處理器 panic 已恢復").Len() == 0 {
			continue
		}
		for range 250 {
			if round%10 == 0 {
				reset()
				deps.World.RemoveNpc(npcObj)
				id := npcIDs[g.r.IntN(len(npcIDs))]
				tmpl := deps.Npcs.Get(id)
				deps.World.AddNpc(&world.NpcInfo{ID: npcObj, NpcID: id, Impl: tmpl.Impl, Name: tmpl.Name, Level: tmpl.Level, MapID: 4, X: 33000, Y: 33001, HP: 100, MaxHP: 100})
			}
			round++
			data := g.payload(op)
			// 模擬「剛和 NPC 對話完」的狀態，讓後續封包能進入對應流程
			p.TempID = npcObj
			_ = reg.Dispatch(sess, packet.StateInWorld, data)
			checkBag(t, "opcode "+strconv.Itoa(opcode), p)
			drain(sess)
			drain(otherSess)
		}
	}
	for _, e := range logs.FilterMessage("處理器 panic 已恢復").All() {
		t.Errorf("panic：%v", e.ContextMap())
	}
	t.Logf("送出 %d 個封包", round)
}
