package system

import (
	"context"
	"strconv"
	"strings"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

const (
	townOrcishForest int32 = 4 // 燃柳村莊

	townFixTaxRate   = 2      // 固定稅（百分比），每月分給居民
	townSettleDay    = 25     // 遊戲中每月結算的日子
	townRetryTicks   = 60 * 5 // 換日處理失敗後隔多久重試
	townMinPayRecord = 500    // 領福利金需要的本月貢獻度

	townWithdrawn int32 = -1 // HomeTownID：本月退出，下個月才能再登記
)

// TownStore 村莊的存取。
type TownStore interface {
	LoadAll(ctx context.Context) ([]persist.TownRow, error)
	AddSales(ctx context.Context, townID int32, sales, tax, fixTax int64) error
	StartDay(ctx context.Context) error
	SettleMonth(ctx context.Context, online []persist.TownResident) (map[int32]int32, error)
}

// TownSystem 村莊居民、村長與福利金（Java: HomeTownTimeController、TownTable）。Phase 3 (PostUpdate)。
type TownSystem struct {
	world *world.State
	deps  *handler.Deps
	store TownStore
	towns map[int32]persist.TownRow
	today func() int // 遊戲中的日期
	day   int        // 已處理過的日期
	wait  int

	sold     map[int32]townSales // 村莊 → 還沒寫進資料庫的營業額
	soldWait int                 // 再過幾個 tick 寫入營業額
}

// townSales 是一個村莊的營業額與稅收。
type townSales struct{ sales, tax, fixTax int64 }

func NewTownSystem(ws *world.State, deps *handler.Deps, store TownStore) *TownSystem {
	today := func() int { return world.GameTimeNow().Day() }
	return &TownSystem{world: ws, deps: deps, store: store, today: today, day: today(), sold: map[int32]townSales{}}
}

// Load 載入村長與稅率。
func (s *TownSystem) Load(ctx context.Context) error {
	rows, err := s.store.LoadAll(ctx)
	if err != nil {
		return err
	}
	s.towns = make(map[int32]persist.TownRow, len(rows))
	for _, row := range rows {
		s.towns[row.TownID] = row
	}
	return nil
}

func (s *TownSystem) Phase() coresys.Phase { return coresys.PhasePostUpdate }

func (s *TownSystem) Update(_ time.Duration) {
	if s.soldWait--; s.soldWait <= 0 {
		s.SaveSales()
	}
	if s.wait > 0 {
		s.wait--
		return
	}
	day := s.today()
	if day == s.day {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s.SaveSales() // 換日前賣的算在前一天
	next := s.startDay
	if day == townSettleDay {
		next = s.settleMonth
	}
	if err := next(ctx); err != nil {
		s.deps.Log.Error("村莊換日處理失敗", zap.Int("day", day), zap.Error(err))
		s.wait = townRetryTicks
		return
	}
	s.day = day
	if err := s.Load(ctx); err != nil {
		s.deps.Log.Error("重新載入村莊失敗", zap.Error(err))
	}
}

func (s *TownSystem) startDay(ctx context.Context) error { return s.store.StartDay(ctx) }

// settleMonth 每月結算：選出村長、發放福利金並重新計算貢獻度。
func (s *TownSystem) settleMonth(ctx context.Context) error {
	var online []persist.TownResident
	s.world.AllPlayers(func(p *world.PlayerInfo) {
		online = append(online, persist.TownResident{CharID: p.CharID, HomeTownID: p.HomeTownID, Contribution: p.Contribution})
	})
	pays, err := s.store.SettleMonth(ctx, online)
	if err != nil {
		return err
	}
	if err := s.Load(ctx); err != nil {
		s.deps.Log.Error("重新載入村長失敗", zap.Error(err))
	}
	s.world.AllPlayers(func(p *world.PlayerInfo) {
		p.Contribution = 0
		p.TownPay = pays[p.CharID]
		p.HomeTownID = max(p.HomeTownID, 0)
		p.Dirty = true
		if leader := s.towns[p.HomeTownID].LeaderName; leader != "" {
			p.Session.Send(buildTownLeader(leader))
		}
	})
	return nil
}

// buildTownLeader 通知居民新的村長（Java: S_PacketBox MSG_TOWN_LEADER）。
func buildTownLeader(name string) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(23)
	w.WriteS(name)
	return w.Bytes()
}

// TaxRate implements handler.TownManager。
func (s *TownSystem) TaxRate(npcID int32) int32 {
	town := s.deps.Towns.ByShop(npcID)
	if town == nil {
		return 0
	}
	return s.towns[town.ID].TaxRate + townFixTaxRate
}

// AddSales implements handler.TownManager。
func (s *TownSystem) AddSales(npcID int32, sales int64) {
	town := s.deps.Towns.ByShop(npcID)
	if town == nil || sales <= 0 {
		return
	}
	rate := int64(s.towns[town.ID].TaxRate)
	tax, fixTax := sales/100*rate, sales/100*townFixTaxRate
	if rate > 0 { // 有村莊稅時，零頭也至少收 1
		tax, fixTax = max(tax, 1), max(fixTax, 1)
	}
	sum := s.sold[town.ID]
	s.sold[town.ID] = townSales{sum.sales + sales, sum.tax + tax, sum.fixTax + fixTax}
}

// SaveSales 把累計的營業額寫進資料庫，和城堡的稅收一樣隔 taxEvery 一次；寫不進去的下次再試。關閉伺服器前也要呼叫。
func (s *TownSystem) SaveSales() {
	s.soldWait = taxEvery
	if len(s.sold) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for townID, sum := range s.sold {
		if err := s.store.AddSales(ctx, townID, sum.sales, sum.tax, sum.fixTax); err != nil {
			s.deps.Log.Error("記錄村莊營業額失敗", zap.Int32("town", townID), zap.Error(err))
			continue
		}
		delete(s.sold, townID)
	}
}

// Talk implements handler.TownManager。
func (s *TownSystem) Talk(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo) bool {
	page := ""
	if town := s.deps.Towns.ByMaster(npc.NpcID); town != nil {
		page = "othertown"
		if player.HomeTownID == town.ID {
			page = "hometown"
		}
	} else if town := s.deps.Towns.ByAdviser(npc.NpcID); town != nil {
		page = "secretary2"
		if player.HomeTownID == town.ID && s.isLeader(player) {
			page = "secretary1"
		}
	}
	if page == "" {
		return false
	}
	handler.SendHypertext(sess, npc.ID, page)
	return true
}

func (s *TownSystem) isLeader(player *world.PlayerInfo) bool {
	return player.HomeTownID > 0 && s.towns[player.HomeTownID].LeaderID == player.CharID
}

// Action implements handler.TownManager。
func (s *TownSystem) Action(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, action string) bool {
	town := s.deps.Towns.ByMaster(npc.NpcID)
	if town == nil {
		return false
	}
	switch strings.ToLower(action) {
	case "set":
		s.register(sess, player, town.ID)
	case "clear":
		switch {
		case player.HomeTownID == town.ID:
			player.HomeTownID, player.Contribution, player.Dirty = townWithdrawn, 0, true
		case player.HomeTownID > 0:
			handler.SendServerMessage(sess, 756) // 你是其他村莊的居民
		}
	case "ask":
		if leader := s.towns[town.ID].LeaderName; leader != "" {
			handler.SendHypertextWithData(sess, npc.ID, "owner", []string{leader})
		} else {
			handler.SendHypertext(sess, npc.ID, "noowner")
		}
		return true
	case "get":
		s.payResident(sess, player)
	case "townscore":
		if player.HomeTownID > 0 {
			handler.SendServerMessageStr(sess, 1569, strconv.Itoa(int(player.Contribution)))
		}
		return true
	default:
		return false
	}
	handler.SendHypertext(sess, npc.ID, "") // 關閉對話
	return true
}

// register 登記成為居民，費用為等級平方的 10 倍。
func (s *TownSystem) register(sess *net.Session, player *world.PlayerInfo, townID int32) {
	switch {
	case player.HomeTownID == townWithdrawn:
		handler.SendServerMessage(sess, 759) // 剛退出，過一段時間才能再登記
	case player.HomeTownID == townID:
	case player.HomeTownID > 0:
		if home := s.deps.Towns.Get(player.HomeTownID); home != nil {
			handler.SendServerMessageStr(sess, 758, home.Name) // 你目前登記的村莊是 %0
		}
	case player.Level < 10:
		handler.SendServerMessage(sess, 757) // 10 級以上才能登記
	default:
		cost := int32(player.Level) * int32(player.Level) * 10
		if countHeld(player.Inv, world.AdenaItemID) < cost {
			handler.SendServerMessageStr(sess, 337, "$4") // 金幣不足
			return
		}
		consumeUnequipped(sess, player, world.AdenaItemID, cost)
		player.HomeTownID, player.Contribution, player.Dirty = townID, 0, true
	}
}

// payResident 發放福利金，依本月貢獻度與是否為村長加成。
func (s *TownSystem) payResident(sess *net.Session, player *world.PlayerInfo) {
	switch {
	case player.TownPay < 1:
		handler.SendServerMessage(sess, 767) // 沒有村莊支援費
		return
	case player.Contribution < townMinPayRecord:
		handler.SendServerMessage(sess, 766) // 貢獻度不足
		return
	case player.HomeTownID <= 0:
		return
	}
	bonus := 1.0
	switch c := player.Contribution; {
	case c >= 3000:
		bonus = 4
	case c >= 1000: // 每 500 點多 0.5 倍
		bonus = 1 + float64(c/500-1)*0.5
	}
	if s.isLeader(player) {
		bonus++
	}
	pay := int64(float64(player.TownPay) * bonus)
	if !player.Inv.StackFits(world.AdenaItemID, pay) {
		handler.SendServerMessageStr(sess, 166, "所持有的金幣超過2,000,000,000。")
		return
	}
	if _, ok := s.deps.ItemCreate.GiveItem(sess, player, world.AdenaItemID, int32(pay)); !ok {
		return
	}
	player.TownPay, player.Dirty = 0, true
	handler.SendServerMessageStr(sess, 761, strconv.FormatInt(pay, 10))
}

// townReturn 隨機挑一個村莊的落點；沒有這個村莊時去說話之島。
func townReturn(deps *handler.Deps, townID int32) (x, y int32, mapID int16) {
	town := deps.Towns.Get(townID)
	if town == nil {
		loc := deps.Scripting.Getback(0, 0, 0, false)
		return int32(loc.X), int32(loc.Y), int16(loc.Map)
	}
	loc := town.Return[world.RandInt(len(town.Return))]
	return loc[0], loc[1], town.MapID
}
