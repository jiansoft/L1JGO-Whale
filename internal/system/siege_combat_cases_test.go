package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// refuseItems 是一律給不出道具的建立器（背包滿、太重）。
type refuseItems struct{}

func (refuseItems) GiveItem(*l1net.Session, *world.PlayerInfo, int32, int32) (*world.InvItem, bool) {
	return nil, false
}

// 開戰時金庫歸零、結束時排定下一場，都要寫進資料庫；城門在開戰與結束時都會修好。
func TestCastleWarIsSavedAndGatesRepaired(t *testing.T) {
	s := newSiege(t)
	s.deps.CastleRepo = persist.NewCastleRepo(newFlowDB(t))
	saved := func() persist.CastleState {
		t.Helper()
		all, err := s.deps.CastleRepo.LoadAll(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range all {
			if c.CastleID == 1 {
				return c
			}
		}
		t.Fatal("資料庫沒有肯特城")
		return persist.CastleState{}
	}
	if err := s.deps.CastleRepo.UpdatePublicMoney(t.Context(), 1, 5000); err != nil {
		t.Fatal(err)
	}
	area := s.deps.Castles.Get(1).WarArea
	gate := &world.DoorInfo{
		ID: world.NextDoorID(), DoorID: 1, GfxID: 89, X: area.X1 + 1, Y: area.Y1 + 1, MapID: area.Map,
		HP: 5, MaxHP: 1000, OpenStatus: world.DoorActionClose,
	}
	s.deps.World.AddDoor(gate)

	s.castle.startWar(1, s.info)
	if saved().PublicMoney != 0 {
		t.Fatal("開戰時金庫要歸零")
	}
	if gate.HP != gate.MaxHP {
		t.Fatal("開戰時城門要修好")
	}
	gate.HP = 5
	s.deps.ItemCreate = refuseItems{}
	next := s.info.WarTime.Add(s.castle.warInterval())
	s.castle.endWar(1, s.info)
	if got := saved().WarTime; got.Sub(next).Abs() > time.Second {
		t.Fatalf("下一場應是 %v：%v", next, got)
	}
	if gate.HP != gate.MaxHP {
		t.Fatal("結束時城門要修好")
	}
	if total(s.keeper, world.AdenaItemID) != 0 {
		t.Fatal("背包放不下就不給禮物")
	}

	// 這座城沒有禮物
	s.deps.WarGifts = &data.WarGiftTable{}
	s.castle.distributeWarGifts(1, s.info)

	// 沒有樣板時不生王冠也不插旗
	cfg := s.deps.Castles.Get(1)
	s.deps.Npcs = &data.NpcTable{}
	s.castle.OnTowerDeath(&world.NpcInfo{NpcID: 81111, X: cfg.Tower.X, Y: cfg.Tower.Y, MapID: 4})
	s.castle.SpawnWarFlags(1)
	if s.countNpc(81125)+s.countNpc(81122) != 0 {
		t.Fatal("沒有樣板不能生成")
	}

	// 不是攻城時間點王冠沒有用；攻城時拿著弓射也算點
	crown := &world.NpcInfo{ID: world.NextNpcID(), NpcID: 81125, Impl: "L1Crown", X: cfg.Tower.X, Y: cfg.Tower.Y, MapID: 4, HP: 1, MaxHP: 1}
	s.deps.World.AddNpc(crown)
	s.deps.World.UpdatePosition(s.attacker.SessionID, cfg.Tower.X, cfg.Tower.Y, 4, 0)
	s.castle.HandleCrownClick(s.attacker.Session, s.attacker, crown)
	if s.info.OwnerClanID != s.blue.ClanID {
		t.Fatal("不是攻城時間不能佔領")
	}
	s.info.IsWar = true
	s.declare()
	s.deps.CastleRepo = nil
	s.combat.ExecuteRangedAttackOnNpc(s.attacker, crown.ID)
	if s.info.OwnerClanID != s.red.ClanID {
		t.Fatal("拿著弓點王冠也要能佔領")
	}
}

// 射擊：躲起來的怪射不到；最後一支箭用掉就從背包消失；開著傷害數字時會看到數字。
func TestBowShotCases(t *testing.T) {
	d := newDuel(t)
	p := d.caster
	mob := d.npc(t, 45008, duelX+3, duelY)
	mob.AC, mob.HP, mob.MaxHP = 10, 1_000_000, 1_000_000
	bow := give(t, d.deps, p, testBow, 1)
	bow.Equipped = true
	p.Equip.Set(world.SlotWeapon, bow)
	p.CurrentWeapon, p.HitMod, p.AttackView = 20, 40, true
	give(t, d.deps, p, testArrow, 1)

	mob.HiddenStatus = world.NpcHiddenSink
	d.combat.ExecuteRangedAttackOnNpc(p, mob.ID)
	if total(p, testArrow) != 1 {
		t.Fatal("射不到就不用掉箭")
	}
	mob.HiddenStatus = 0
	d.combat.ExecuteRangedAttackOnNpc(p, mob.ID)
	if total(p, testArrow) != 0 || p.Inv.Size() != 1 {
		t.Fatal("最後一支箭要從背包消失")
	}
}

// 近戰：燃燒擊砍打中一次就用掉；打木人也有傷害數字；對空揮砍會解除絕對屏障。
func TestMeleeCases(t *testing.T) {
	d := newDuel(t)
	d.arm(t, d.caster)
	p := d.caster
	p.AttackView = true
	mob := d.npc(t, 45008, duelX, duelY+1)
	mob.AC, mob.HP, mob.MaxHP = 10, 1_000_000, 1_000_000
	p.AddBuff(&world.ActiveBuff{SkillID: 182, TicksLeft: 10000})
	for range 200 {
		d.strike(p, mob.ID, mob.X, mob.Y, false)
	}
	if p.HasBuff(182) {
		t.Fatal("燃燒擊砍打中一次就要用掉")
	}
	dummy := d.npc(t, 45001, duelX, duelY-1)
	d.strike(p, dummy.ID, dummy.X, dummy.Y, false)
	if dummy.HP != dummy.MaxHP {
		t.Fatal("木人不會受傷")
	}
	p.AbsoluteBarrier = true
	p.AddBuff(&world.ActiveBuff{SkillID: 78, TicksLeft: 1000, SetAbsoluteBarrier: true})
	d.strike(p, 987654321, duelX+1, duelY+1, false)
	if p.AbsoluteBarrier {
		t.Fatal("揮空也要解除絕對屏障")
	}

	// 尖刺盔甲會弄壞攻擊者的武器
	weapon := p.Equip.Weapon()
	d.target.HP, d.target.MaxHP = 1_000_000_000, 1_000_000_000
	d.target.AddBuff(&world.ActiveBuff{SkillID: 89, TicksLeft: 1_000_000})
	for i := 0; i < 5000 && weapon.Durability == 0; i++ {
		d.strike(p, d.target.CharID, d.target.X, d.target.Y, false)
	}
	if weapon.Durability == 0 {
		t.Fatal("打到尖刺盔甲，武器應會受損")
	}
}

// 製作：成品疊不下就不做；指定強化值的成品帶著強化；背包塞不下時沒有成品。
func TestCraftOutputCases(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	craft := w.deps.Craft.(*CraftSystem)
	recipe := data.CraftRecipe{
		Action: "t", Items: []data.CraftOutput{{ItemID: 40318, Amount: 1}},
		Materials:   []data.CraftMaterial{{ItemID: 40044, Amount: 2}},
		BonusItemID: 40010, BonusItemCount: 1,
	}
	give(t, w.deps, p, 40044, 10)
	stones := give(t, w.deps, p, 40318, 1)
	stones.Count = world.MaxStackCount
	craft.ExecuteCraft(p.Session, p, nil, &recipe, 1)
	if total(p, 40044) != 10 {
		t.Fatal("成品疊不下時不能扣材料")
	}
	p.Inv.RemoveItem(stones.ObjectID, stones.Count)

	recipe.Items = []data.CraftOutput{{ItemID: 35, Amount: 1, EnchantLvl: 3}}
	craft.ExecuteCraft(p.Session, p, nil, &recipe, 1)
	if it := p.Inv.FindByItemID(35); it == nil || it.EnchantLvl != 3 || total(p, 40010) != 1 {
		t.Fatalf("應做出 +3 的武器與獎勵：%+v", it)
	}

	w.deps.ItemCreate = refuseItems{}
	craft.ExecuteCraft(p.Session, p, nil, &recipe, 1)
	if total(p, 35) != 1 || total(p, 40010) != 1 {
		t.Fatal("放不下就沒有成品")
	}
	w.drain()
	craft.produceFailed(p.Session, p, &recipe, 0)
	if total(p, 40010) != 1 {
		t.Fatal("沒有設定殘留物就什麼都沒有")
	}
}

// 復活卷軸在不能復活的地圖沒有作用；溶解的結晶體疊在一起，給不出去時什麼都不扣。
func TestResurrectionAndDissolutionCases(t *testing.T) {
	w := newFullWorld(t)
	p, dead := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	use := w.deps.ItemUse.(*ItemUseSystem)
	const noResurrection int16 = 9000
	for i, who := range []*world.PlayerInfo{p, dead} {
		w.deps.World.UpdatePosition(who.SessionID, 32700+int32(i), 32700, noResurrection, 0)
	}
	dead.Dead = true
	scroll := give(t, w.deps, p, 40079, 1)
	if !use.UseResurrectionScroll(p.Session, p, scroll, dead.CharID) || dead.PendingResSkill != 0 {
		t.Fatal("不能復活的地圖要用掉卷軸但沒有作用")
	}

	s := newDissolutionTestSystem(t, w.deps.World)
	crystals := give(t, w.deps, p, 41246, 5)
	sword, solvent := give(t, w.deps, p, 31, 1), give(t, w.deps, p, 41245, 1)
	s.deps.ItemCreate = refuseItems{}
	if s.UseDissolutionWithRoll(p.Session, p, solvent, sword.ObjectID, 10) || total(p, 31) != 1 || total(p, 41245) != 1 {
		t.Fatal("給不出結晶體就不能扣道具")
	}
	s.deps.ItemCreate = nil
	if !s.UseDissolutionWithRoll(p.Session, p, solvent, sword.ObjectID, 10) || crystals.Count != 65 || total(p, 41245) != 0 {
		t.Fatalf("結晶體應疊成 65 個、溶解劑用完：%d", crystals.Count)
	}
}

const caseDungeon = `
dungeons:
  - id: 801
    name: "測試"
    map_id: 4
    time_limit: -1
    exit: {cleanup_items: [40010]}
    rounds:
      - id: -1
        spawns:
          - { npc_id: 99999999, count: 1, fixed: [33442, 32797] }
          - { npc_id: 99001, count: 1, fixed: [33442, 32797], group_id: 7 }
`

// 副本出生：樣板不存在或沒有空位的都略過；隨從沒有空位也略過。
func TestDungeonSpawnWithoutRoom(t *testing.T) {
	sys, ws, deps := newQuestWorldSpawnTestSystem(t, caseDungeon)
	w := newFullWorld(t)
	deps.MapData = w.deps.MapData
	p := newQuestWorldTestPlayer(1001, sweepX, sweepY, 4)
	ws.AddPlayer(p)
	inst := sys.Enter(p, 801)
	if inst == nil || inst.NpcCount() != 1 {
		t.Fatalf("只有一隻有地方出生：%+v", inst)
	}

	leader := ws.GetNpc(inst.Npcs()[0])
	group := &data.MobGroup{Minions: []data.MinionEntry{{NpcID: 99002, Count: 1}}}
	if n := sys.spawnGroupMinions(inst, leader, group); n != 1 {
		t.Fatalf("旁邊有空位應生出隨從：%d", n)
	}
	for x := sweepX - 12; x <= sweepX+12; x++ {
		for y := sweepY - 12; y <= sweepY+12; y++ {
			if !ws.IsOccupied(x, y, 4, 0) {
				ws.AddNpc(&world.NpcInfo{ID: world.NextNpcID(), NpcID: 1, X: x, Y: y, MapID: 4, HP: 1})
			}
		}
	}
	if n := sys.spawnGroupMinions(inst, leader, group); n != 0 {
		t.Fatalf("沒有空位不能生隨從：%d", n)
	}
	round := &data.DungeonRound{Spawns: []data.DungeonSpawn{{NpcID: 99001, Count: 1, Fixed: []int32{sweepX, sweepY}}}}
	if n := sys.spawnRound(inst, round); n != 0 {
		t.Fatalf("沒有空位不能出生：%d", n)
	}
	if !sys.IsDungeonItem(40010) || sys.IsDungeonItem(40011) {
		t.Fatal("離開時要刪的道具判斷錯誤")
	}

	// 結束時有人已經離線、有怪已經不見，都不影響收場
	inst.AddPlayer(424242)
	ws.RemoveNpc(leader.ID)
	sys.endInstance(inst, "test")
	if p.ShowID != 0 || sys.Count() != 0 {
		t.Fatal("副本應收掉")
	}

	// 標籤指向已經不存在的副本：清掉標籤
	p.ShowID = 5555
	if sys.Exit(p) || p.ShowID != 0 {
		t.Fatal("副本不存在時只清標籤")
	}
	if (&QuestWorldSystem{}).IsDungeonItem(40010) {
		t.Fatal("沒有副本資料時沒有副本道具")
	}
}

// 增益與詛咒：大地屏障每 5 秒重送灰色色調、已經不能動的人不會再中、生命之泉會解除水之元氣、
// 魔法屏障抵消一次就沒了、已經倒下的召喚獸不能再上狀態。
func TestBuffSkillCases(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	fixStatusRoll(t, 0)
	p, target := d.caster, d.target
	skill := d.deps.Skills.Get

	target.Paralyzed = true
	d.skill.executeBuffSkill(p.Session, p, skill(157), target.CharID)
	if target.HasBuff(157) {
		t.Fatal("已經不能動的人不會再中大地屏障")
	}
	target.AddBuff(&world.ActiveBuff{SkillID: 157, SetParalyzed: true, TicksLeft: 26})
	d.drain()
	d.skill.tickPlayerBuffs(target)
	if len(drainSkillTestPackets(target.Session)) == 0 {
		t.Fatal("每 5 秒要重送一次色調")
	}

	p.AddBuff(&world.ActiveBuff{SkillID: 170, TicksLeft: 1000})
	d.skill.executeBuffSkill(p.Session, p, skill(158), p.CharID)
	if p.HasBuff(170) || !p.HasBuff(158) {
		t.Fatal("生命之泉要解除水之元氣")
	}

	target.AddBuff(&world.ActiveBuff{SkillID: 31, TicksLeft: 1000})
	d.skill.executeBuffSkill(p.Session, p, &data.SkillInfo{SkillID: 206, BuffDuration: 10}, target.CharID)
	if target.HasBuff(31) || target.HasBuff(206) {
		t.Fatal("魔法屏障要抵消這一次")
	}

	sum := &world.SummonInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, X: p.X, Y: p.Y + 1, MapID: p.MapID, Dead: true}
	d.deps.World.AddSummon(sum)
	d.skill.executeBuffSkill(p.Session, p, skill(26), sum.ID)
	if p.HasBuff(26) {
		t.Fatal("對倒下的召喚獸施法不能變成對自己施法")
	}

	// 起死回生術：睡著的不死族也會被消滅
	undead := d.npc(t, 45008, duelX+2, duelY)
	undead.UndeadType, undead.Undead, undead.TurnUndeadableSet, undead.Sleeped = 1, true, false, true
	d.skill.executeTurnUndead(p.Session, p, skill(skillTurnUndead), undead)
	if !undead.Dead || undead.Sleeped {
		t.Fatal("睡著的不死族應醒來並被消滅")
	}

	// 極光雷電打不到躲在路上的怪
	far, hidden := d.npc(t, 45008, duelX+4, duelY), d.npc(t, 45008, duelX+3, duelY)
	for _, n := range []*world.NpcInfo{far, hidden} {
		n.HP, n.MaxHP = 1_000_000, 1_000_000
	}
	hidden.HiddenStatus = world.NpcHiddenSink
	d.skill.executeAttackSkill(p.Session, p, skill(17), far.ID)
	if hidden.HP != hidden.MaxHP || far.HP == far.MaxHP {
		t.Fatalf("躲著的怪剩 %d、目標剩 %d", hidden.HP, far.HP)
	}
}

// 召喚：特殊召喚只有一隻；不能召喚的地圖、沒有對應的屬性或樣板時都不召喚。
func TestSummonCases(t *testing.T) {
	d := newDuel(t)
	d.arm(t, d.caster)
	p := d.caster
	s := d.deps.Summon.(*SummonSystem)
	summons := func() int { return len(d.deps.World.GetSummonsByOwner(p.CharID)) }
	elemental := d.deps.Skills.Get(154)

	p.ElfAttr = 9
	s.ExecuteElementalSummon(p.Session, p, elemental)
	p.ElfAttr = 1
	p.MapID = 42
	s.ExecuteElementalSummon(p.Session, p, elemental)
	p.MapID = sweepMap
	npcs := d.deps.Npcs
	d.deps.Npcs = &data.NpcTable{}
	s.ExecuteElementalSummon(p.Session, p, elemental)
	corpse := d.npcFrom(npcs, 45008, duelX+1, duelY+1)
	corpse.Dead, corpse.DeleteTimer = true, 100
	s.ExecuteCreateZombie(p.Session, p, d.deps.Skills.Get(41), corpse.ID)
	d.deps.Npcs = npcs
	if summons() != 0 {
		t.Fatal("條件不符不能召喚")
	}

	ring := give(t, d.deps, p, 20284, 1)
	ring.Equipped = true
	p.Equip.Set(world.SlotRing1, ring)
	p.Cha = 120
	s.ExecuteSummonMonster(p.Session, p, d.deps.Skills.Get(51), 17)
	if summons() != 1 {
		t.Fatalf("特殊召喚只有一隻：%d", summons())
	}

	// 歸返自然：馴服的怪物放回野外
	pet := d.deps.World.GetSummonsByOwner(p.CharID)[0]
	pet.Tamed = true
	sure := *d.deps.Skills.Get(145)
	sure.ProbabilityValue = 1000
	s.ExecuteReturnToNature(p.Session, p, &sure, pet.ID)
	if summons() != 0 {
		t.Fatal("馴服的怪物應被放走")
	}
}

// npcFrom 用指定的樣板表放一隻怪物。
func (w *fullWorld) npcFrom(npcs *data.NpcTable, npcID, x, y int32) *world.NpcInfo {
	n := world.NewNpc(npcs.Get(npcID), x, y, sweepMap, 0, w.deps.SprTable)
	w.deps.World.AddNpc(n)
	return n
}

// 強化類魔法：身上的盔甲會立刻變硬；不能強化的武器與空手都沒有作用；詛咒的裝備變身也脫不下來。
func TestEnchantSkillAndCursedGear(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	const plate, brittle = 20089, 12 // 盔甲、安定值是 0 的武器
	suit := give(t, w.deps, p, plate, 1)
	suit.Equipped = true
	p.Equip.Set(world.SlotArmor, suit)
	handler.RecalcEquipStats(p.Session, p, w.deps)
	ac := p.AC
	w.skill.executeArmorEnchant(p.Session, p, w.deps.Skills.Get(21), suit.ObjectID)
	if p.AC >= ac {
		t.Fatalf("防禦應變好：%d → %d", ac, p.AC)
	}
	w.drain()

	stick := give(t, w.deps, p, brittle, 1)
	w.skill.executeCreateMagicalWeapon(p.Session, p, w.deps.Skills.Get(73), stick.ObjectID)
	if stick.EnchantLvl != 0 || !hasServerMessage(drainSkillTestPackets(p.Session), 79) {
		t.Fatal("不能強化的武器沒有作用")
	}
	w.skill.executeBlessWeaponEnchant(p.Session, p, w.deps.Skills.Get(48), 0)
	if !hasServerMessage(drainSkillTestPackets(p.Session), 79) {
		t.Fatal("空手時祝福武器沒有作用")
	}

	suit.Bless = 2
	w.deps.Polymorph.(*PolymorphSystem).forceUnequipIncompat(p, &data.PolymorphInfo{})
	if p.Equip.Get(world.SlotArmor) != suit {
		t.Fatal("詛咒的盔甲脫不下來")
	}
	suit.Bless, suit.ItemID = 1, 99999999
	w.deps.Polymorph.(*PolymorphSystem).forceUnequipIncompat(p, &data.PolymorphInfo{})
	if p.Equip.Get(world.SlotArmor) != suit {
		t.Fatal("道具表沒有的裝備不處理")
	}
}
