package system

import (
	"time"

	"github.com/l1jgo/server/internal/config"
	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
)

// RegenSystem handles HP/MP regeneration for all online players.
// Phase 3 (PostUpdate) — runs every tick, internal counters gate actual regen.
//
// Java reference:
//   - HpRegeneration.java: 1-second timer, accumulator with level-based threshold
//   - MpRegeneration.java: 1-second timer, fixed 64-point threshold (16 seconds)
//
// 每秒（5 ticks）加一次點數：沒動作 4 點、走路 2 點、攻擊 1 點，
// 累積到門檻（回血看等級與職業，回魔固定 64 點）就回復一次。
type RegenSystem struct {
	world     *world.State
	lua       *scripting.Engine
	houses    *data.HouseTable
	cfg       *config.Config
	tickCount int

	// 環境扣血（水下、魔族神殿、古代空間）。沒呼叫 SetEnvDrain 就不扣。
	isUnderwater func(mapID int16) bool
	kill         func(p *world.PlayerInfo)
}

// 環境扣血的常數，對齊 Java HpRegeneration.java。
const (
	buffUnderwaterBreath int32 = 1003  // 伊娃的祝福（水中呼吸）
	itemDeepWaterBoots   int32 = 20207 // 深水長靴
	itemFixedRing        int32 = 21048 // 修好的戒指
	itemFixedEarring     int32 = 21049 // 修好的耳環
	itemFixedNecklace    int32 = 21050 // 修好的項鍊
	itemGoldenWings      int32 = 20049 // 巨蟻女皇的金翅膀

	underwaterDrain int32 = 20 // 水下每次回血判定扣的 HP
	hazardMapDrain  int32 = 10 // 魔族神殿、古代空間每次扣的 HP

	mapDemonTemple int16 = 410 // 魔族神殿
	mapAncient1    int16 = 2000
	mapAncient2    int16 = 2001
)

const (
	mpRegenThreshold = 64 // 回一次魔要累積的點數
	restHPBonus      = 5  // 旅館、世界樹旁每次多回的 HP
	restMPBonus      = 3  // 旅館、世界樹旁每次多回的 MP

	buffBerserk int32 = 55 // 狂暴術

	mapFirstInn int16 = 16384 // 旅館的房間與會議室，每隔 512 一張，共 18 張
	mapLastInn  int16 = 25088
	innMapStep  int16 = 512

	worldTreeX   int32 = 33055
	worldTreeY   int32 = 32336
	worldTreeMap int16 = 4
)

// SetEnvDrain 啟用環境扣血：isUnderwater 查地圖是否水下，kill 處理 HP 扣到 0 的死亡。
func (s *RegenSystem) SetEnvDrain(isUnderwater func(mapID int16) bool, kill func(p *world.PlayerInfo)) {
	s.isUnderwater, s.kill = isUnderwater, kill
}

func NewRegenSystem(ws *world.State, lua *scripting.Engine, houses *data.HouseTable, cfg *config.Config) *RegenSystem {
	return &RegenSystem{world: ws, lua: lua, houses: houses, cfg: cfg}
}

func (s *RegenSystem) Phase() coresys.Phase { return coresys.PhasePostUpdate }

func (s *RegenSystem) Update(_ time.Duration) {
	s.tickCount++

	if s.tickCount%5 != 0 {
		return
	}
	s.world.AllPlayers(func(p *world.PlayerInfo) {
		s.tickHPRegen(p)
		if p.RegenMPAcc += p.RegenPoints(); p.RegenMPAcc >= mpRegenThreshold {
			p.RegenMPAcc = 0
			s.tickMPRegen(p)
		}
		p.RegenPace = 0
	})
}

// tickHPRegen runs once per second. Uses accumulator to determine when to actually regen.
func (s *RegenSystem) tickHPRegen(p *world.PlayerInfo) {
	if p.Dead || p.HP <= 0 {
		return
	}
	// 環境扣血要在滿血時照樣進行（Java：newHp = hp + 回復 - 扣血，最後才限制在上限內）
	drains := s.envDrains(p)
	if p.HP >= p.MaxHP && len(drains) == 0 {
		return
	}
	// 絕對屏障期間停止 HP 回復（Java: pc.stopHpRegeneration）
	if p.AbsoluteBarrier {
		return
	}

	p.RegenHPAcc += p.RegenPoints()

	// Regen interval from Lua (level + class based)
	threshold := s.lua.GetHPRegenInterval(int(p.Level), int(p.ClassType))
	if threshold < 1 {
		threshold = 1
	}
	if p.RegenHPAcc < threshold*world.RegenIdle {
		return
	}
	p.RegenHPAcc = 0

	// Calculate HP regen amount via Lua
	weight := int(p.Inv.Weight242(world.PlayerMaxWeight(p)))
	if playerHasEquippedItem(p, itemGoldenWings) {
		weight = 0 // 負重再高也照樣回血；回魔沒有這個效果
	}
	amount := s.lua.CalcHPRegenAmount(scripting.HPRegenContext{
		Level:             int(p.Level),
		Con:               int(p.Con),
		HPR:               int(p.HPR),
		InitialHPR:        p.InitBonus.HPR,
		Food:              int(p.Food),
		WeightPct:         weight,
		HasExoticVitalize: p.HasBuff(169),
		HasAdditionalFire: p.HasBuff(176),
		Berserk:           p.HasBuff(buffBerserk),
		Bonus:             int(s.houseHPBonus(p)+s.lifeStreamHPBonus(p)) + restingPlaces(p)*restHPBonus,
	})
	if amount == 0 && len(drains) == 0 {
		return
	}

	newHP := p.HP + int32(amount)
	if newHP < 1 {
		newHP = 1 // 回復減少的裝備不會讓人死亡
	}
	// 環境扣血：每項扣完都檢查，歸零就死亡（GM 停在 1）
	for _, d := range drains {
		newHP -= d
		if newHP >= 1 {
			continue
		}
		if p.AccessLevel >= 200 {
			newHP = 1
			continue
		}
		p.HP = 0
		p.Dirty = true
		sendHPUpdatePacket(p.Session, p.HP, p.MaxHP)
		if s.kill != nil {
			s.kill(p)
		}
		return
	}
	if newHP > p.MaxHP {
		newHP = p.MaxHP
	}
	if newHP == p.HP {
		return
	}
	p.HP = newHP
	p.Dirty = true
	sendHPUpdatePacket(p.Session, p.HP, p.MaxHP)
}

// tickMPRegen 回一次魔。
func (s *RegenSystem) tickMPRegen(p *world.PlayerInfo) {
	if p.Dead || p.MP >= p.MaxMP {
		return
	}
	// 絕對屏障期間停止 MP 回復（Java: pc.stopMpRegeneration）
	if p.AbsoluteBarrier {
		return
	}

	// Calculate MP regen amount via Lua
	maxW := world.PlayerMaxWeight(p)
	amount := s.lua.CalcMPRegenAmount(scripting.MPRegenContext{
		Wis:               int(p.Wis),
		MPR:               int(p.MPR),
		InitialMPR:        p.InitBonus.MPR,
		Food:              int(p.Food),
		WeightPct:         int(p.Inv.Weight242(maxW)),
		HasExoticVitalize: p.HasBuff(169),
		HasAdditionalFire: p.HasBuff(176),
		HasBluePotion:     p.HasBuff(1002),
		Bonus:             int(s.houseMPBonus(p)) + restingPlaces(p)*restMPBonus,
	})
	if amount == 0 {
		return
	}

	newMP := p.MP + int32(amount)
	if newMP < 0 {
		newMP = 0
	}
	if newMP > p.MaxMP {
		newMP = p.MaxMP
	}
	if newMP == p.MP {
		return
	}
	p.MP = newMP
	p.Dirty = true
	sendMPUpdatePacket(p.Session, p.MP, p.MaxMP)
}

// restingPlaces 是玩家身處幾個能好好休息的地方：旅館房間，以及世界樹旁（只有妖精）。
func restingPlaces(p *world.PlayerInfo) (n int) {
	if p.MapID >= mapFirstInn && p.MapID <= mapLastInn && (p.MapID-mapFirstInn)%innMapStep == 0 {
		n++
	}
	if p.ClassType == classElf && p.MapID == worldTreeMap && npcTargetInScreenLikeJava(p.X, p.Y, worldTreeX, worldTreeY) {
		n++
	}
	return n
}

// envDrains 列出這次回血判定要扣的 HP（依 Java 的順序：水下、古代空間、魔族神殿）。
// Java: HpRegeneration.regenHp / isUnderwater / isLv50Quest。
func (s *RegenSystem) envDrains(p *world.PlayerInfo) []int32 {
	var drains []int32
	if s.isUnderwater != nil && s.isUnderwater(p.MapID) && !s.breathesUnderwater(p) {
		drains = append(drains, underwaterDrain)
	}
	hazard := p.MapID == mapAncient1 || p.MapID == mapAncient2 || p.MapID == mapDemonTemple
	if hazard && s.lifeStreamHPBonus(p) == 0 { // 生命之泉範圍內不扣
		drains = append(drains, hazardMapDrain)
	}
	return drains
}

// breathesUnderwater 水下不扣血的條件：穿深水長靴、有伊娃的祝福，或同時穿齊修好的戒指、耳環、項鍊。
func (s *RegenSystem) breathesUnderwater(p *world.PlayerInfo) bool {
	if p.HasBuff(buffUnderwaterBreath) {
		return true
	}
	worn := map[int32]bool{}
	for _, it := range p.Equip.Slots {
		if it != nil {
			worn[it.ItemID] = true
		}
	}
	return worn[itemDeepWaterBoots] || (worn[itemFixedRing] && worn[itemFixedEarring] && worn[itemFixedNecklace])
}

// isInHouse 判斷玩家是否在血盟小屋範圍內。
// Java: HprExecutor/MprExecutor 檢查 isInHouse(x,y,mapid) 或 isInHouse(mapid)
func (s *RegenSystem) isInHouse(p *world.PlayerInfo) bool {
	if s.houses == nil {
		return false
	}
	// 快速路徑：地下盟屋 mapID
	if s.houses.IsHouseMap(p.MapID) {
		return true
	}
	// 地面範圍檢查
	return s.houses.FindHouseAt(p.X, p.Y, p.MapID) != nil
}

// houseHPBonus 回傳血盟小屋 HP 回復加成。
func (s *RegenSystem) houseHPBonus(p *world.PlayerInfo) int32 {
	if s.cfg != nil && s.cfg.Gameplay.HouseHPRBonus > 0 && s.isInHouse(p) {
		return int32(s.cfg.Gameplay.HouseHPRBonus)
	}
	return 0
}

func (s *RegenSystem) lifeStreamHPBonus(p *world.PlayerInfo) int32 {
	if s.world == nil {
		return 0
	}
	for _, effect := range s.world.GetNearbyGroundEffectsInShow(p.X, p.Y, p.MapID, p.ShowID) {
		if effect.Type == world.GroundEffectLifeStream && chebyshevDist(effect.X, effect.Y, p.X, p.Y) < 4 {
			return 3
		}
	}
	return 0
}

// houseMPBonus 回傳血盟小屋 MP 回復加成。
func (s *RegenSystem) houseMPBonus(p *world.PlayerInfo) int32 {
	if s.cfg != nil && s.cfg.Gameplay.HouseMPRBonus > 0 && s.isInHouse(p) {
		return int32(s.cfg.Gameplay.HouseMPRBonus)
	}
	return 0
}

// ---------- Packet helpers ----------
// These duplicate the minimal packet builders to avoid circular import with handler/.

func sendHPUpdatePacket(sess *net.Session, hp, maxHP int32) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_HIT_POINT)
	w.WriteD(hp)
	w.WriteD(maxHP)
	sess.Send(w.Bytes())
}

func sendMPUpdatePacket(sess *net.Session, mp, maxMP int32) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_MANA_POINT)
	w.WriteD(mp)
	w.WriteD(maxMP)
	sess.Send(w.Bytes())
}
