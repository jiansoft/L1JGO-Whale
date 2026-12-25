package system

import (
	"net"
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// dragonField 是一位帶著龍之鑰匙的玩家和下午三點的屠龍副本系統。
type dragonField struct {
	*fullWorld
	*testing.T
	sys *DragonSlayerSystem
	p   *world.PlayerInfo
}

func newDragonField(t *testing.T) *dragonField {
	w := newFullWorld(t)
	f := &dragonField{fullWorld: w, T: t, sys: w.deps.DragonSlayer.(*DragonSlayerSystem), p: w.player(t, 1, "甲")}
	client, server := net.Pipe()
	t.Cleanup(func() { _ = client.Close() })
	f.p.Session = l1net.NewSession(server, 1, 8, 1<<14, 0, zap.NewNop()) // 一次會送很多封包，佇列要夠大
	t.Cleanup(f.p.Session.Close)
	w.sessions[0] = f.p.Session
	f.clock(15)
	give(t, w.deps, f.p, dragonKeyItem, 20)
	return f
}

func (f *dragonField) clock(hour int) {
	f.sys.now = func() time.Time { return time.Date(2026, 12, 24, hour, 0, 0, 0, time.Local) }
}

func (f *dragonField) keys() int32 { return countOf(f.p, dragonKeyItem) }

// seconds 讓副本系統前進幾秒，回傳玩家這段時間收到的訊息編號。
func (f *dragonField) seconds(n int) []uint16 {
	f.drain()
	for range n * 5 {
		f.sys.Update(0)
	}
	return f.messages(f.p)
}

func (f *dragonField) messages(p *world.PlayerInfo) (ids []uint16) {
	for _, pkt := range drainSkillTestPackets(p.Session) {
		for _, id := range dragonMessages {
			if hasServerMessage([][]byte{pkt}, id) {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

var dragonMessages = func() []uint16 {
	ids := []uint16{1536, 1537, 1567, 1582, 1583, 1584, 1626, 1643}
	for id := uint16(1570); id <= 1581; id++ {
		ids = append(ids, id)
	}
	for id := uint16(1657); id <= 1669; id++ {
		ids = append(ids, id)
	}
	return ids
}()

func (f *dragonField) open(gate int32) *dragonRun {
	f.Helper()
	before := f.sys.runs
	f.sys.OpenPortal(f.p.Session, f.p, gate)
	for slot, run := range f.sys.runs {
		if run != before[slot] {
			return run
		}
	}
	return nil
}

func (f *dragonField) talk(p *world.PlayerInfo, npcID int32) {
	f.Helper()
	for _, npc := range f.deps.World.NpcList() {
		if npc.NpcID == npcID && npc.MapID == p.MapID {
			f.sys.Talk(p.Session, p, npc)
			return
		}
	}
	f.Fatalf("地圖 %d 沒有 NPC %d", p.MapID, npcID)
}

// gate 在玩家旁邊放一個副本內的傳送 NPC 並點擊。
func (f *dragonField) gate(p *world.PlayerInfo, npcID int32) {
	f.Helper()
	n := f.npc(f.T, npcID, p.X, p.Y+1)
	f.deps.World.UpdateNpcPosition(n.ID, p.X, p.Y+1, 0)
	n.MapID = p.MapID
	f.sys.Talk(p.Session, p, n)
	f.deps.World.RemoveNpc(n.ID)
}

// 從開門到巨龍谷入口的完整流程，兩種龍各跑一次。
func TestDragonSlayerFullRun(t *testing.T) {
	for i, lair := range dragonLairs {
		t.Run(lair.name, func(t *testing.T) {
			f := newDragonField(t)
			run := f.open(int32(i))
			if run == nil || f.keys() != 19 || run.portal.NpcID != lair.portalNpc {
				t.Fatalf("應開啟龍門並消耗一把鑰匙，剩 %d", f.keys())
			}
			f.talk(f.p, lair.portalNpc)
			mapID := firstLairMap + int16(i*lairsPerDragon)
			if f.p.MapID != mapID || f.p.X != lair.entryX || f.p.Y != lair.entryY {
				t.Fatalf("應進入副本入口：%d (%d,%d)", f.p.MapID, f.p.X, f.p.Y)
			}
			if msgs := f.seconds(300); len(msgs) != 0 || run.begun {
				t.Fatalf("還沒進棲息地不應開始：%v", msgs)
			}

			f.gate(f.p, 81301+2*int32(i))
			if f.p.X < lair.x1 || f.p.X > lair.x2 || f.p.Y < lair.y1 || f.p.Y > lair.y2 {
				t.Fatalf("應進入棲息地：(%d,%d)", f.p.X, f.p.Y)
			}
			if msgs := f.seconds(149); len(msgs) != 0 {
				t.Fatalf("前 150 秒不應有訊息：%v", msgs)
			}
			total := []int{31, 60, 60}
			for stage, id := range lair.dragons {
				var want []uint16
				for _, line := range lair.lines[stage] {
					want = append(want, line.msg)
				}
				if run.sealed != (stage > 0) {
					t.Fatalf("第 %d 階段的龍出現前，封鎖入場=%v", stage+1, run.sealed)
				}
				if msgs := f.seconds(total[stage] - 1); !slices.Equal(msgs, want) || run.dragon != nil {
					t.Fatalf("第 %d 階段訊息 %v，應為 %v", stage+1, msgs, want)
				}
				f.seconds(2)
				if run.dragon == nil || run.dragon.NpcID != id || run.dragon.MapID != mapID {
					t.Fatalf("第 %d 階段應出現 %d", stage+1, id)
				}
				if chebyshev(run.dragon.X, run.dragon.Y, lair.dragonX, lair.dragonY) >= dragonSpread {
					t.Errorf("龍的位置不對：(%d,%d)", run.dragon.X, run.dragon.Y)
				}
				if msgs := f.seconds(60); len(msgs) != 0 || run.stage != stage {
					t.Fatalf("龍還活著不應前進：%v", msgs)
				}
				f.deps.World.UpdatePosition(f.p.SessionID, run.dragon.X+1, run.dragon.Y, mapID, 0)
				handleNpcDeath(run.dragon, f.p, nil, f.deps)
			}

			want := []uint16{lair.lastWords, lair.victory, 1582, 1583, 1584}
			if msgs := f.seconds(31); !slices.Equal(msgs, want) {
				t.Fatalf("結尾訊息 %v，應為 %v", msgs, want)
			}
			if !f.p.HasBuff(lair.bloodstain) || f.p.MapID != mapID {
				t.Fatal("應得到血痕，且還沒被送走")
			}
			f.seconds(5)
			if f.p.MapID != 4 || f.p.X != 33710 || f.deps.World.GetNpc(run.lair.portalNpc) != nil || run.portal != nil {
				t.Fatalf("副本結束應送回威頓村：%d (%d,%d)", f.p.MapID, f.p.X, f.p.Y)
			}
			if f.sys.valley == nil || f.sys.valley.X != 33726 || f.sys.valley.MapID != 4 {
				t.Fatal("應開啟隱匿的巨龍谷入口")
			}

			// 同一個編號 5 分鐘後才能重開
			f.seconds(298)
			if f.sys.runs[run.slot] == nil {
				t.Fatal("冷卻中不可重開")
			}
			f.seconds(3)
			if f.sys.runs[run.slot] != nil {
				t.Fatal("冷卻結束應可重開")
			}
		})
	}
}

// 開門的條件：時間、選項、鑰匙與名額；不成功都不消耗鑰匙。
func TestDragonPortalOpening(t *testing.T) {
	f := newDragonField(t)
	for _, gate := range []int32{-1, 2, 3, 99} {
		f.open(gate)
	}
	for _, hour := range []int{8, 11} {
		f.clock(hour)
		f.drain()
		f.open(0)
		if msgs := f.messages(f.p); !slices.Equal(msgs, []uint16{1643}) {
			t.Errorf("%d 點應暫停使用：%v", hour, msgs)
		}
	}
	f.clock(12)
	f.p.Dead = true
	f.open(0)
	f.p.Dead = false
	if f.keys() != 20 || f.sys.FreeGates() != [4]bool{true, true} {
		t.Fatalf("沒開成不應消耗鑰匙：%d", f.keys())
	}

	for i := range lairsPerDragon {
		if run := f.open(0); run == nil || run.slot != i {
			t.Fatalf("第 %d 個龍門", i+1)
		}
	}
	if f.open(0) != nil || f.keys() != 14 || f.sys.FreeGates() != [4]bool{false, true} {
		t.Fatalf("安塔瑞斯最多六個：剩 %d 把", f.keys())
	}
	f.clock(7)
	if run := f.open(1); run == nil || run.mapID() != 1011 {
		t.Fatal("法利昂不受安塔瑞斯名額影響")
	}

	f.p.Inv = world.NewInventory()
	f.drain()
	run, msgs := f.open(1), f.messages(f.p)
	if run != nil || !slices.Equal(msgs, []uint16{1567}) {
		t.Errorf("沒有鑰匙應提示：%v", msgs)
	}
}

// 入場限制：人數、已開打、血痕；點不到的門沒有反應。
func TestDragonPortalEntry(t *testing.T) {
	f := newDragonField(t)
	run := f.open(0)
	enter := func(p *world.PlayerInfo) []uint16 {
		f.deps.World.UpdatePosition(p.SessionID, run.portal.X, run.portal.Y+1, run.portal.MapID, 0)
		f.drain()
		f.talk(p, 81273)
		return f.messages(p)
	}
	applyBless(f.deps, f.p, bloodstainFafurion, 60)
	if msgs := enter(f.p); len(msgs) != 0 || f.p.MapID != 1005 {
		t.Fatalf("別種龍的血痕不影響：%v", msgs)
	}
	applyBless(f.deps, f.p, bloodstainAntharas, 60)
	if msgs := enter(f.p); !slices.Equal(msgs, []uint16{1626}) || f.p.MapID == 1005 {
		t.Fatalf("有血痕不能進：%v", msgs)
	}

	f.p.ActiveBuffs = nil
	for id := range int32(lairMaxPlayers) {
		guest := f.player(t, 100+id, "客")
		f.deps.World.UpdatePosition(guest.SessionID, 32600, 32742, 1005, 0)
	}
	if msgs := enter(f.p); !slices.Equal(msgs, []uint16{1536}) {
		t.Errorf("滿員應拒絕：%v", msgs)
	}
	f.deps.World.UpdatePosition(100, sweepX, sweepY, sweepMap, 0)
	run.sealed = true
	if msgs := enter(f.p); !slices.Equal(msgs, []uint16{1537}) {
		t.Errorf("開打後應拒絕：%v", msgs)
	}
	run.sealed = false

	f.deps.World.UpdatePosition(f.p.SessionID, run.portal.X+21, run.portal.Y, run.portal.MapID, 0)
	f.sys.Talk(f.p.Session, f.p, run.portal)
	if f.p.MapID == 1005 {
		t.Error("太遠不能進")
	}
	f.deps.World.UpdatePosition(f.p.SessionID, run.portal.X+1, run.portal.Y, run.portal.MapID, 0)
	f.p.Dead = true
	f.sys.Talk(f.p.Session, f.p, run.portal)
	f.p.Dead = false
	if f.p.MapID == 1005 {
		t.Error("死亡時不能進")
	}
	f.sys.Talk(f.p.Session, f.p, f.npc(t, 81275, f.p.X, f.p.Y)) // 不屬於任何副本的門
	if f.p.MapID != sweepMap {
		t.Error("沒有副本的門不應傳送")
	}
}

// 兩小時到了：不管打到哪裡都關閉，送走所有人並清空副本。
func TestDragonPortalExpires(t *testing.T) {
	f := newDragonField(t)
	run := f.open(0)
	portal := run.portal
	dead := f.player(t, 2, "死者")
	f.talk(f.p, 81273)
	f.talk(dead, 81273)
	f.gate(f.p, 81301)
	f.seconds(181)
	dragon := run.dragon
	if dragon == nil {
		t.Fatal("龍應已出現")
	}
	dead.Dead, dead.HP = true, 0
	f.deps.World.AddGroundItem(&world.GroundItem{ID: 9001, X: f.p.X, Y: f.p.Y, MapID: 1005})
	f.deps.World.AddGroundItem(&world.GroundItem{ID: 9002, X: sweepX, Y: sweepY, MapID: sweepMap})
	door := &world.DoorInfo{ID: 9003, DoorID: 7001, X: 32630, Y: 32800, MapID: 1005, OpenStatus: world.DoorActionClose}
	f.deps.World.AddDoor(door)
	door.Open()

	run.life = 1
	f.seconds(4)
	if run.portal != nil || f.deps.World.GetNpc(portal.ID) != nil || f.p.MapID != 1005 {
		t.Fatal("時間到門扉先消失，5 秒後才送走")
	}
	f.seconds(2)
	if f.p.MapID != 4 || dead.MapID == 1005 || dead.Dead {
		t.Errorf("應送走所有人：%d、%d 死亡=%v", f.p.MapID, dead.MapID, dead.Dead)
	}
	if f.deps.World.GetNpc(dragon.ID) != nil || f.deps.World.GetGroundItem(9001) != nil || f.deps.World.GetGroundItem(9002) == nil {
		t.Error("應清掉副本裡的龍與地面物品，別張地圖不受影響")
	}
	if door.OpenStatus != world.DoorActionClose {
		t.Error("副本的門應關上")
	}
	if f.p.HasBuff(bloodstainAntharas) {
		t.Error("沒打倒最後的龍不應有血痕")
	}
}

// 巨龍谷入口存在 24 小時，已經開著就不再開一個。
func TestHiddenValleyPortal(t *testing.T) {
	f := newDragonField(t)
	f.sys.openValley(nil)
	valley := f.sys.valley
	f.sys.openValley(nil)
	if valley == nil || f.sys.valley != valley {
		t.Fatal("只應有一個入口")
	}
	run := f.open(0)
	f.sys.finish(run)
	if len(run.steps) != 1 {
		t.Error("入口已存在時直接關閉副本")
	}

	f.deps.World.UpdatePosition(f.p.SessionID, valley.X, valley.Y+1, 4, 0)
	for level, html := range map[int16]string{29: "dsecret3", 30: "dsecret1", 51: "dsecret1", 52: "dsecret2"} {
		f.p.Level = level
		f.drain()
		f.sys.Talk(f.p.Session, f.p, valley)
		pkts := drainSkillTestPackets(f.p.Session)
		if len(pkts) != 1 || !slices.Contains([]string{html}, string(pkts[0][5:5+len(html)])) {
			t.Errorf("等級 %d 應顯示 %s", level, html)
		}
	}
	f.sys.valleyTicks = 1
	f.seconds(1)
	if f.sys.valley != nil || f.deps.World.GetNpc(valley.ID) != nil {
		t.Error("時間到應消失")
	}
}

// 副本內的傳送點；沒有副本時（例如 GM 直接進去）只傳送。
func TestLairGates(t *testing.T) {
	f := newDragonField(t)
	for npcID, gate := range lairGates {
		mapID := int16(1005)
		if npcID == 81303 || npcID == 81304 {
			mapID = 1011
		}
		f.deps.World.UpdatePosition(f.p.SessionID, 32700, 32700, mapID, 0)
		f.deps.MapData.SetImpassable(mapID, gate.x, gate.y, false) // 地圖是共用的，清掉別的測試站過的格子
		passable := f.deps.MapData.IsPassablePoint(mapID, gate.x, gate.y)
		f.gate(f.p, npcID)
		if f.p.MapID != mapID || f.p.X != gate.x || f.p.Y != gate.y {
			t.Errorf("%d 應到 (%d,%d)，實際 (%d,%d)", npcID, gate.x, gate.y, f.p.X, f.p.Y)
		}
		if !passable {
			t.Errorf("%d 的目的地不能站", npcID)
		}
	}
	run := f.open(0)
	f.p.MapID = run.mapID()
	f.gate(f.p, 81302)
	if run.begun {
		t.Error("出口不應開始計時")
	}
}

// 每個副本都能從入口走到棲息地入口（途中要踩傳送點），棲息地裡也走得到龍與出口。
func TestLairsAreConnected(t *testing.T) {
	maps := newFullWorld(t).deps.MapData
	portals, err := data.LoadPortalTable(yamlDir + "portal_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	type point struct{ x, y int32 }
	reach := func(mapID int16, from point) map[point]bool {
		seen, queue := map[point]bool{from: true}, []point{from}
		visit := func(p point) {
			if !seen[p] {
				seen[p] = true
				queue = append(queue, p)
			}
		}
		for len(queue) > 0 {
			at := queue[0]
			queue = queue[1:]
			for h := range 8 {
				next := point{at.x + npcHeadingDX[h], at.y + npcHeadingDY[h]}
				if portal := portals.Get(next.x, next.y, mapID); portal != nil && portal.DstMapID == mapID {
					visit(point{portal.DstX, portal.DstY})
				} else if maps.IsPassableIgnoreOccupant(mapID, at.x, at.y, h) {
					visit(next)
				}
			}
		}
		return seen
	}
	near := func(seen map[point]bool, x, y int32) bool {
		for p := range seen {
			if chebyshev(p.x, p.y, x, y) <= 2 {
				return true
			}
		}
		return false
	}
	gates := [][2]point{ // 各種龍的棲息地入口與出口 NPC 的位置
		{{32703, 32670}, {32796, 32661}},
		{{32941, 32671}, {32993, 32841}},
	}
	for slot := range len(dragonLairs) * lairsPerDragon {
		kind := slot / lairsPerDragon
		lair, mapID := dragonLairs[kind], firstLairMap+int16(slot)
		if !near(reach(mapID, point{lair.entryX, lair.entryY}), gates[kind][0].x, gates[kind][0].y) {
			t.Errorf("%d：從入口走不到棲息地入口", mapID)
		}
		inside := lairGates[81301+2*int32(kind)]
		seen := reach(mapID, point{inside.x, inside.y})
		if !near(seen, lair.dragonX, lair.dragonY) || !near(seen, gates[kind][1].x, gates[kind][1].y) {
			t.Errorf("%d：棲息地裡走不到龍或出口", mapID)
		}
	}
}

// 血痕：能力、對法利昂的傷害、死亡與相消術都洗不掉、到期取消圖示。
func TestDragonBloodstain(t *testing.T) {
	f := newDragonField(t)
	p := f.p
	fafurion, wolf := f.npc(t, 97045, p.X+1, p.Y), f.npc(t, 45005, p.X+2, p.Y)
	if got := playerDamageToNpc(p, fafurion, 101); got != 101 {
		t.Errorf("沒有血痕：%d", got)
	}
	ac, water, wind := p.AC, p.WaterRes, p.WindRes
	f.drain()
	applyBless(f.deps, p, bloodstainAntharas, bloodstainSeconds)
	if !hasBloodstainIcon(drainSkillTestPackets(p.Session), 82, 4320) {
		t.Error("應顯示 4320 分鐘的圖示")
	}
	applyBless(f.deps, p, bloodstainFafurion, bloodstainSeconds)
	if p.AC != ac-2 || p.WaterRes != water+50 || p.WindRes != wind+50 {
		t.Errorf("防禦 %d 水 %d 風 %d", p.AC-ac, p.WaterRes-water, p.WindRes-wind)
	}
	if a, b := playerDamageToNpc(p, fafurion, 101), playerDamageToNpc(p, wolf, 101); a != 151 || b != 101 {
		t.Errorf("法利昂 %d、一般怪物 %d", a, b)
	}

	f.deps.Skill.CancelAllBuffs(p)
	f.deps.Death.KillPlayer(p, "測試")
	if !p.HasBuff(bloodstainAntharas) || !p.HasBuff(bloodstainFafurion) {
		t.Error("相消術與死亡都不應解除血痕")
	}
	ac, water = p.AC+2, p.WaterRes-50
	p.ActiveBuffs[bloodstainAntharas].TicksLeft = 1
	f.drain()
	f.skill.tickPlayerBuffs(p)
	if icon := hasBloodstainIcon(drainSkillTestPackets(p.Session), 82, 0); !icon || p.AC != ac || p.WaterRes != water {
		t.Errorf("到期應取消圖示並還原能力：圖示=%v 防禦=%d 水=%d", icon, p.AC-ac, p.WaterRes-water)
	}
	if handler.SendBloodstain(p.Session, 1, 5) {
		t.Error("一般技能不是血痕")
	}
}

func hasBloodstainIcon(pkts [][]byte, icon byte, minutes uint16) bool {
	return slices.ContainsFunc(pkts, func(p []byte) bool {
		return len(p) >= 5 && p[1] == 100 && p[2] == icon && uint16(p[3])|uint16(p[4])<<8 == minutes
	})
}

// 每一階段的龍都會用技能，而且真的會傷到人。
func TestDragonsUseSkills(t *testing.T) {
	f := newDragonField(t)
	for _, lair := range dragonLairs {
		for _, id := range lair.dragons {
			skills := f.deps.MobSkills.Get(id)
			if len(skills) == 0 {
				t.Errorf("%d 沒有技能", id)
				continue
			}
			for _, sk := range skills {
				if sk.SkillID != 0 && f.deps.Skills.Get(int32(sk.SkillID)) == nil {
					t.Errorf("%d 的技能 %d 不存在", id, sk.SkillID)
				}
				if sk.SummonID != 0 && f.deps.Npcs.Get(int32(sk.SummonID)) == nil {
					t.Errorf("%d 召喚的 %d 不存在", id, sk.SummonID)
				}
			}
			resetPlayer(f.p, 1)
			f.inField(t, f.p)
			f.p.HP, f.p.MaxHP = 1_000_000, 1_000_000
			dragon := f.npc(t, id, f.p.X+1, f.p.Y)
			dragon.AggroTarget = f.p.SessionID
			AddHate(dragon, f.p.SessionID, 1)
			for range 600 {
				f.npcAI.Update(200 * time.Millisecond)
				f.drain()
			}
			if len(dragon.MobSkillUseCounts) == 0 || f.p.HP == f.p.MaxHP {
				t.Errorf("%d 用過的技能 %v，玩家血量 %d", id, dragon.MobSkillUseCounts, f.p.HP)
			}
			for _, n := range f.deps.World.NpcList() {
				f.deps.World.RemoveNpc(n.ID)
			}
		}
	}
}
