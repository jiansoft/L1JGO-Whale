package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 環境扣血（Java HpRegeneration）：水下 20、魔族神殿與古代空間 10，
// 深水長靴、伊娃的祝福、修好的三件套可免水下扣血，生命之泉範圍內不扣 10 的那種。
func TestRegenEnvDrain(t *testing.T) {
	w := newFullWorld(t)
	ws := w.deps.World
	const water, temple, plain = int16(1011), int16(410), int16(4)

	var killed []*world.PlayerInfo
	regen := NewRegenSystem(ws, w.deps.Scripting, w.deps.Houses, w.deps.Config)
	regen.SetEnvDrain(func(m int16) bool { return m == water },
		func(p *world.PlayerInfo) { killed = append(killed, p) })

	// 回復量固定壓到最低（CON 低、飢餓度不影響），讓 20 或 10 的扣血一定看得出來。
	setup := func(id int32, mapID int16, hp int32) *world.PlayerInfo {
		p := w.player(t, id, "p")
		p.MapID, p.HP, p.MaxHP, p.Con, p.Level, p.Food = mapID, hp, 500, 10, 50, 100
		return p
	}
	tick := func(p *world.PlayerInfo) {
		p.RegenHPAcc = 1000 // 直接跨過回復間隔
		regen.tickHPRegen(p)
	}

	// 滿血在水下也會扣；一般地圖滿血不動
	p := setup(1, water, 500)
	tick(p)
	if p.HP >= 500 {
		t.Errorf("水下滿血也要扣血 HP=%d", p.HP)
	}
	p = setup(2, plain, 500)
	tick(p)
	if p.HP != 500 {
		t.Errorf("一般地圖滿血不該變 HP=%d", p.HP)
	}

	// 免扣血的三種方式
	p = setup(3, water, 500)
	p.AddBuff(&world.ActiveBuff{SkillID: buffUnderwaterBreath, TicksLeft: 100})
	tick(p)
	if p.HP != 500 {
		t.Errorf("伊娃的祝福水下不該扣血 HP=%d", p.HP)
	}
	p = setup(4, water, 500)
	p.Equip.Set(world.SlotBoots, &world.InvItem{ItemID: itemDeepWaterBoots})
	tick(p)
	if p.HP != 500 {
		t.Errorf("深水長靴水下不該扣血 HP=%d", p.HP)
	}
	p = setup(5, water, 500)
	p.Equip.Set(world.SlotRing1, &world.InvItem{ItemID: itemFixedRing})
	p.Equip.Set(world.SlotEarring, &world.InvItem{ItemID: itemFixedEarring})
	tick(p)
	if p.HP >= 500 {
		t.Errorf("只穿兩件修好的裝備仍要扣血 HP=%d", p.HP)
	}
	p = setup(6, water, 500)
	p.Equip.Set(world.SlotRing1, &world.InvItem{ItemID: itemFixedRing})
	p.Equip.Set(world.SlotEarring, &world.InvItem{ItemID: itemFixedEarring})
	p.Equip.Set(world.SlotAmulet, &world.InvItem{ItemID: itemFixedNecklace})
	tick(p)
	if p.HP != 500 {
		t.Errorf("修好的戒指、耳環、項鍊穿齊水下不該扣血 HP=%d", p.HP)
	}

	// 魔族神殿扣 10，生命之泉範圍內不扣
	p = setup(7, temple, 500)
	tick(p)
	if p.HP >= 500 {
		t.Errorf("魔族神殿要扣血 HP=%d", p.HP)
	}
	p = setup(8, temple, 500)
	ws.AddGroundEffect(&world.GroundEffect{
		ID: world.NextGroundEffectID(), NpcID: 81169, Type: world.GroundEffectLifeStream,
		X: p.X, Y: p.Y, MapID: temple, ShowID: p.ShowID,
	})
	tick(p)
	if p.HP != 500 {
		t.Errorf("生命之泉範圍內不該扣血 HP=%d", p.HP)
	}

	// 扣到 0：一般玩家死亡，GM 停在 1
	killed = nil
	p = setup(9, water, 5)
	tick(p)
	if p.HP != 0 || len(killed) != 1 || killed[0] != p {
		t.Errorf("HP 不夠扣要死亡 HP=%d killed=%d", p.HP, len(killed))
	}
	killed = nil
	p = setup(10, water, 5)
	p.AccessLevel = 200
	tick(p)
	if p.HP != 1 || len(killed) != 0 {
		t.Errorf("GM 不會死，HP 停在 1：HP=%d killed=%d", p.HP, len(killed))
	}

	// 沒啟用環境扣血（舊的呼叫方式）：水下不扣
	plainRegen := NewRegenSystem(ws, w.deps.Scripting, w.deps.Houses, w.deps.Config)
	p = setup(11, water, 500)
	p.RegenHPAcc = 1000
	plainRegen.tickHPRegen(p)
	if p.HP != 500 {
		t.Errorf("沒設定扣血函式就不扣 HP=%d", p.HP)
	}
}
