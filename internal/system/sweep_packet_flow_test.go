package system

// 經由正式的封包 registry 對整套系統送出固定種子的封包，並在各種角色狀態下重複：
// 血盟君主與盟員、隊伍、交易中、攻城中、死亡、異常狀態、背包滿、副本中、GM。
// 檢查不會 panic、背包內容保持合法、HP/MP 不為負。

import (
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/dialog"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

// sweepWorld 是接上資料庫的完整世界與三位角色。
type sweepWorld struct {
	*fullWorld
	db      *persist.DB
	players []*world.PlayerInfo
	rng     *rand.Rand
	strings []string
	npcIDs  []int32
	ids     []int32
}

// handlerStrings 取出處理器原始碼裡 case 子句的字串，作為 NPC 動作與 GM 指令的來源。
func handlerStrings(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("../handler/*.go")
	if err != nil {
		t.Fatal(err)
	}
	quoted := regexp.MustCompile(`"([^"\\%]{1,24})"`)
	seen := map[string]bool{}
	var out []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(src), "\n") {
			if !strings.HasPrefix(strings.TrimSpace(line), "case ") {
				continue
			}
			for _, m := range quoted.FindAllStringSubmatch(line, -1) {
				if !seen[m[1]] {
					seen[m[1]] = true
					out = append(out, m[1])
				}
			}
		}
	}
	return out
}

func newSweepWorld(t *testing.T, seed uint64) *sweepWorld {
	t.Helper()
	db := newFlowDB(t)
	w := newFullWorld(t)
	d := w.deps
	d.AccountRepo, d.CharRepo = persist.NewAccountRepo(db), persist.NewCharacterRepo(db)
	d.ItemRepo, d.ClanRepo = persist.NewItemRepo(db), persist.NewClanRepo(db)
	d.WarehouseRepo, d.BuffRepo = persist.NewWarehouseRepo(db), persist.NewBuffRepo(db)
	d.BoardRepo, d.MailRepo = persist.NewBoardRepo(db), persist.NewMailRepo(db)
	d.CastleRepo, d.HouseRepo = persist.NewCastleRepo(db), persist.NewHouseRepo(db)
	d.PetRepo, d.QuestRepo = persist.NewPetRepo(db), persist.NewQuestRepo(db)
	d.BuddyRepo, d.ExcludeRepo = persist.NewBuddyRepo(db), persist.NewExcludeRepo(db)
	d.WALRepo, d.InnRepo = persist.NewWALRepo(db), persist.NewInnRepo(db)
	d.Castle = NewCastleSystem(d)
	d.Auction = NewAuctionSystem(d.World, d, persist.NewAuctionRepo(db))
	dungeons, err := data.LoadDungeonTable(yamlDir + "quest_dungeons.yaml")
	if err != nil {
		t.Fatal(err)
	}
	d.QuestWorld = NewQuestWorldSystem(d.World, dungeons, d)
	regs, err := dialog.LoadAll("../../data/dialogs")
	if err != nil {
		t.Fatal(err)
	}
	d.Dialogs = dialog.NewManager()
	d.Dialogs.SetAll(regs)
	handler.SetDialogManagerForLive(d)

	s := &sweepWorld{fullWorld: w, db: db, rng: rand.New(rand.NewPCG(seed, seed+1))}
	for _, name := range []string{"甲", "乙", "丙"} {
		if _, err := d.AccountRepo.Create(t.Context(), name, "pw-123456", "", ""); err != nil {
			t.Fatal(err)
		}
		row := &persist.CharacterRow{AccountName: name, Name: name, Level: 60}
		if err := d.CharRepo.Create(t.Context(), row); err != nil {
			t.Fatal(err)
		}
		s.players = append(s.players, w.player(t, row.ID, name))
	}

	s.strings = handlerStrings(t)
	s.strings = append(s.strings, "甲", "乙", "丙", "不存在", strings.Repeat("長", 40), "1234", "0", "-1", "測試盟")
	// 壓力測試指令一次生一萬隻怪，另有專屬測試
	s.strings = slices.DeleteFunc(s.strings, func(v string) bool { return strings.Contains(v, "stresstest") })
	for id := int32(1); id < 200000; id++ {
		if tmpl := d.Npcs.Get(id); tmpl != nil && tmpl.Impl != "L1Monster" {
			s.npcIDs = append(s.npcIDs, id)
		}
	}
	return s
}

func (s *sweepWorld) pick() int32   { return s.ids[s.rng.IntN(len(s.ids))] }
func (s *sweepWorld) word() string { return s.strings[s.rng.IntN(len(s.strings))] }

// payload 用常見的欄位排列組封包，提高進到處理器深處的機率。
func (s *sweepWorld) payload(op byte) []byte {
	w := packet.NewWriterWithOpcode(op)
	sub := func() { w.WriteC(byte(s.rng.IntN(20))) }
	switch s.rng.IntN(9) {
	case 0:
		w.WriteD(s.pick())
		w.WriteS(s.word())
	case 1:
		w.WriteD(s.pick())
		sub()
		n := s.rng.IntN(4)
		w.WriteH(uint16(n))
		for range n {
			w.WriteD(s.pick())
			w.WriteD(int32(s.rng.IntN(5)))
		}
	case 2:
		sub()
		w.WriteD(s.pick())
		w.WriteD(s.pick())
	case 3:
		w.WriteH(uint16(s.rng.IntN(600)))
		w.WriteD(s.pick())
		sub()
		w.WriteS(s.word())
	case 4:
		w.WriteS(s.word())
		w.WriteS(s.word())
	case 5:
		w.WriteD(s.pick())
		w.WriteD(s.pick())
		w.WriteD(s.pick())
	case 6:
		sub()
		w.WriteS(s.word())
	case 7:
		sub()
		sub()
		w.WriteD(s.pick())
		w.WriteH(uint16(32998 + s.rng.IntN(5)))
		w.WriteH(uint16(32998 + s.rng.IntN(5)))
	default:
		for range s.rng.IntN(8) {
			switch s.rng.IntN(4) {
			case 0:
				sub()
			case 1:
				w.WriteH(uint16(s.rng.IntN(20)))
			case 2:
				w.WriteD(s.pick())
			case 3:
				w.WriteS(s.word())
			}
		}
	}
	return w.RawBytes()
}

const sweepNpcObj = int32(5000)

// arrange 把世界重設成某一種情境。
func (s *sweepWorld) arrange(t *testing.T, scene int) {
	t.Helper()
	d, ws := s.deps, s.deps.World
	for _, n := range ws.NpcList() {
		ws.RemoveNpc(n.ID)
	}
	ws.Clans = world.NewClanManager()
	s.ids = []int32{0, 1, 2, 3, 4, 5, 8, 10, 65, 100, 1000, -1, math.MaxInt32, sweepNpcObj, sweepNpcObj, sweepNpcObj, 262145, 262150}

	itemIDs := []int32{world.AdenaItemID, 40010, 40012, 40018, 40088, 40089, 40096, 40100, 40126, 40314, 40317, 40743, 40308,
		41160, 41246, 40044, 40087, 40074, 40079, 41293, 47103, 40858, 40901, 49016, 1, 35, 9, 20010, 20028, 140074}
	for range 6 {
		itemIDs = append(itemIDs, int32(40000+s.rng.IntN(1500)), int32(20000+s.rng.IntN(400)), int32(1+s.rng.IntN(300)))
	}
	for i, p := range s.players {
		resetPlayer(p, int16((scene+i)%7))
		p.X, p.Y, p.MapID = sweepX+int32(i), sweepY, sweepMap
		p.Level, p.HP, p.MaxHP, p.MP, p.MaxMP = 75, 3000, 3000, 3000, 3000
		p.Cha, p.Str, p.Con = 60, 35, 35
		if ws.GetByCharID(p.CharID) == nil {
			ws.AddPlayer(p)
		}
		ws.UpdatePosition(p.SessionID, sweepX+int32(i), sweepY, sweepMap, 0)
		s.ids = append(s.ids, p.CharID)
		for _, id := range itemIDs {
			info := d.Items.Get(id)
			if info == nil {
				continue
			}
			n := int32(1)
			if info.Stackable {
				n = 2000
			}
			it := give(t, d, p, id, n)
			if i == 0 {
				s.ids = append(s.ids, it.ObjectID)
			}
		}
		p.Inv.FindByItemID(world.AdenaItemID).Count = 50_000_000
		p.Bookmarks = []world.Bookmark{{ID: 1, Name: "家", X: sweepX, Y: sweepY, MapID: sweepMap}}
		for _, sk := range d.Skills.All() {
			p.KnownSpells = append(p.KnownSpells, sk.SkillID)
		}
		// 穿上幾件裝備
		for _, id := range []int32{35, 20010, 20028} {
			if it := p.Inv.FindByItemID(id); it != nil && i == 0 {
				d.Equip.EquipWeapon(p.Session, p, it, d.Items.Get(id))
			}
		}
	}
	p, mate, third := s.players[0], s.players[1], s.players[2]

	clanUp := func(rank int16) {
		clan := &world.ClanInfo{ClanID: 7, ClanName: "測試盟", LeaderID: p.CharID, LeaderName: p.Name, HasHouse: 262145,
			Members: map[int32]*world.ClanMember{}}
		for _, m := range []*world.PlayerInfo{p, mate} {
			clan.Members[m.CharID] = &world.ClanMember{CharID: m.CharID, CharName: m.Name, Rank: world.ClanRankPublic}
			m.ClanID, m.ClanName, m.ClanRank = 7, clan.ClanName, world.ClanRankPublic
		}
		p.ClanRank = rank
		if rank == world.ClanRankPrince {
			p.ClassType = 0
		} else {
			clan.LeaderID, clan.LeaderName = mate.CharID, mate.Name
			mate.ClanRank = world.ClanRankPrince
		}
		ws.Clans.AddClan(clan)
		if c := d.Castle.GetCastle(1); c != nil {
			c.OwnerClanID, c.PublicMoney, c.IsWar = 7, 1_000_000, false
		}
		s.ids = append(s.ids, 7)
	}

	switch scene % 11 {
	case 1:
		clanUp(world.ClanRankPrince)
	case 2:
		clanUp(world.ClanRankPublic)
	case 3:
		ws.Parties.CreateParty(p.CharID, mate.CharID, world.PartyTypeNormal)
		d.Party.ShowPartyInfo(p.Session, p)
	case 4:
		ws.UpdatePosition(mate.SessionID, p.X+1, p.Y, p.MapID, 0)
		p.Heading, mate.Heading = 2, 6
		p.TradePartnerID, mate.TradePartnerID = mate.CharID, p.CharID
		p.TradeWindowOpen, mate.TradeWindowOpen = true, true
	case 5:
		clanUp(world.ClanRankPrince)
		third.ClanID, third.ClanName, third.ClassType = 8, "敵盟", 0
		ws.Clans.AddClan(&world.ClanInfo{ClanID: 8, ClanName: "敵盟", LeaderID: third.CharID,
			Members: map[int32]*world.ClanMember{third.CharID: {CharID: third.CharID, CharName: third.Name, Rank: world.ClanRankPrince}}})
		if c := d.Castle.GetCastle(1); c != nil {
			c.IsWar = true
		}
	case 6:
		p.Dead, p.HP, mate.Dead, mate.HP = true, 0, s.rng.IntN(2) == 0, 100
	case 7:
		for _, m := range []*world.PlayerInfo{p, mate} {
			switch s.rng.IntN(5) {
			case 0:
				m.Paralyzed = true
			case 1:
				m.Silenced = true
			case 2:
				m.Sleeped = true
			case 3:
				m.Invisible = true
			case 4:
				m.PoisonType, m.CurseType, m.AbsoluteBarrier = 1, 1, true
			}
		}
	case 8:
		for p.Inv.Size() < world.MaxInventorySize {
			p.Inv.AddItem(99999998, 1, "佔位", 0, 0, false, 1)
		}
		p.Str, p.Con = 8, 8
	case 9:
		p.AccessLevel = 200
		p.Inv.FindByItemID(world.AdenaItemID).Count = 1
		p.HP, p.MP, p.Level = 1, 0, 5
	case 10:
		if inst := d.QuestWorld.Enter(p, int32(1+s.rng.IntN(5))); inst != nil {
			s.ids = append(s.ids, inst.ID)
		}
	}

	// 一隻功能 NPC 與一隻怪物，外加地上道具
	id := s.npcIDs[s.rng.IntN(len(s.npcIDs))]
	tmpl := d.Npcs.Get(id)
	ws.AddNpc(&world.NpcInfo{ID: sweepNpcObj, NpcID: id, Impl: tmpl.Impl, Name: tmpl.Name, Level: tmpl.Level,
		MapID: p.MapID, ShowID: p.ShowID, X: p.X, Y: p.Y + 1, HP: 100, MaxHP: 100})
	mob := s.npc(t, 45005, p.X, p.Y-1)
	mob.MapID, mob.ShowID = p.MapID, p.ShowID
	ground := &world.GroundItem{ID: world.NextNpcID(), ItemID: 40010, Count: 1, Name: "藥水", X: p.X, Y: p.Y, MapID: p.MapID, ShowID: p.ShowID, TTL: 1000}
	ws.AddGroundItem(ground)
	s.ids = append(s.ids, mob.ID, ground.ID)
	for _, sum := range ws.GetSummonsByOwner(p.CharID) {
		s.ids = append(s.ids, sum.ID)
	}
	for _, pet := range ws.GetPetsByOwner(p.CharID) {
		s.ids = append(s.ids, pet.ID)
	}
	for _, doll := range ws.GetDollsByOwner(p.CharID) {
		s.ids = append(s.ids, doll.ID)
	}
	s.drain()
}

func TestSystemPacketSweep(t *testing.T) {
	s := newSweepWorld(t, 1)
	core, logs := observer.New(zap.ErrorLevel)
	reg := packet.NewRegistry(zap.New(core))
	handler.RegisterAll(reg, s.deps)

	var opcodes []byte
	s.arrange(t, 0)
	for op := range 256 {
		b := byte(op)
		if b == packet.C_OPCODE_REQUEST_ROLL {
			continue
		}
		before := logs.Len()
		if reg.Dispatch(s.players[0].Session, packet.StateInWorld, []byte{b}) != nil && logs.Len() == before {
			continue // 遊戲中不允許
		}
		opcodes = append(opcodes, b)
	}

	tickers := []interface{ Update(time.Duration) }{
		s.skill, s.combat, s.npcAI, s.compAI,
		NewBuffTickSystem(s.deps.World, s.deps), NewVisibilitySystem(s.deps.World, s.deps),
		NewScrollTeleportSystem(s.deps.World, s.deps), NewCraftTradeSystem(s.deps.World, s.deps),
		NewNpcRespawnSystem(s.deps.World, s.deps.MapData, s.deps), NewGroundEffectSystem(s.deps.World, s.deps),
	}
	var ps panics
	p := s.players[0]
	const rounds = 660
	sent := 0
	for round := range rounds {
		s.arrange(t, round)
		for i := range 60 {
			op := opcodes[s.rng.IntN(len(opcodes))]
			// 剛和 NPC 對話完的狀態，讓後續封包能進入對應流程
			p.TempID = sweepNpcObj
			if s.deps.World.GetByCharID(p.CharID) == nil {
				s.deps.World.AddPlayer(p)
			}
			data := s.payload(op)
			label := "opcode " + strconv.Itoa(int(op))
			ps.run(label, func() { _ = reg.Dispatch(p.Session, packet.StateInWorld, data) })
			sent++
			if i%20 == 19 {
				for _, sys := range tickers {
					ps.run(label+" 後的系統更新", func() { sys.Update(200 * time.Millisecond) })
				}
			}
			for _, m := range s.players {
				checkBag(t, label, m)
				if m.HP < 0 || m.MP < 0 {
					t.Fatalf("%s：%s HP=%d MP=%d", label, m.Name, m.HP, m.MP)
				}
			}
			s.drain()
		}
		if t.Failed() {
			break
		}
	}
	seen := map[string]bool{}
	for _, e := range logs.FilterMessage("處理器 panic 已恢復").All() {
		m := e.ContextMap()
		if key := strconv.Itoa(int(m["opcode"].(uint8))); !seen[key] {
			seen[key] = true
			t.Errorf("panic：%v", m)
		}
	}
	ps.report(t)
	t.Logf("送出 %d 個封包", sent)
}

// checkBag 背包裡每一疊數量合理、物件編號不重複。
func checkBag(t *testing.T, label string, p *world.PlayerInfo) {
	t.Helper()
	seen := map[int32]bool{}
	for _, it := range p.Inv.Items {
		if it.Count <= 0 || int64(it.Count) > int64(world.MaxStackCount) {
			t.Fatalf("%s：%s 道具 %d 數量 %d", label, p.Name, it.ItemID, it.Count)
		}
		if seen[it.ObjectID] {
			t.Fatalf("%s：%s 道具物件編號 %d 重複", label, p.Name, it.ObjectID)
		}
		seen[it.ObjectID] = true
	}
}
