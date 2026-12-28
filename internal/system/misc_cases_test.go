package system

// 寵物、祭司、裝備、道具與副本對白的細節。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
)

func TestHierarchTimerAndSpells(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	h := &world.HierarchInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, X: p.X, Y: p.Y, MapID: p.MapID, MP: 20, MaxMP: 100, TimerTicks: 1, BuffSkills: []int32{26, 42, 14}}
	w.deps.World.AddHierarch(h)
	p.AddBuff(&world.ActiveBuff{SkillID: 26, TicksLeft: 100})
	w.compAI.hierarchAutoBuff(h, p)
	if h.MP != 5 || !p.HasBuff(42) || p.HasBuff(14) {
		t.Errorf("已經有的跳過、魔力不夠就停 MP=%d", h.MP)
	}
	w.compAI.tickHierarchs()
	if w.deps.World.GetHierarch(h.ID) != nil {
		t.Error("時間到要離開")
	}
	w.drain()
}

func TestPetLeavesWithOwner(t *testing.T) {
	f := newPetFlow(t)
	pet, collar := f.adopt(t, highWolf)
	f.pets.WithdrawPets(f.owner.Session, f.owner, nil)
	pet.Dead = true
	x := pet.X
	f.compAI.tickPets()
	if pet.X != x || f.deps.World.GetPet(pet.ID) == nil {
		t.Error("倒下的寵物留在原地")
	}
	pet.Dead, pet.Exp = false, 12345
	f.deps.World.RemovePlayer(f.owner.SessionID)
	f.compAI.tickPets()
	row, err := f.deps.PetRepo.LoadByItemObjID(t.Context(), collar.ObjectID)
	if err != nil || row == nil || row.Exp != 12345 || f.deps.World.GetPet(pet.ID) != nil {
		t.Fatalf("主人離線時寵物要存檔後離開 %+v %v", row, err)
	}

	// 魅力不夠就領不出來，也不收錢
	f.deps.World.AddPlayer(f.owner)
	f.owner.Cha = 1
	give(t, f.deps, f.owner, world.AdenaItemID, 1000)
	f.pets.WithdrawPets(f.owner.Session, f.owner, []int32{collar.ObjectID})
	if total(f.owner, world.AdenaItemID) != 1000 {
		t.Error("沒領到就不能收錢")
	}
	f.drain()
}

func TestCompanionStrikes(t *testing.T) {
	f := newCompanionField(t)
	c := petCompanion(f.pet)
	enemy := f.player(t, 2, "乙")
	enemy.HP, enemy.MaxHP = 5000, 5000
	f.place(enemy, f.pet.X+1, f.pet.Y)
	c.strike = npcStrike{hit: 200, dice: 50, str: 100}
	hits := int32(0)
	for range 50 {
		hits += f.compAI.physicalDamage(c, playerFoe(enemy), 0)
	}
	if hits == 0 {
		t.Error("打得到玩家")
	}
	enemy.AbsoluteBarrier = true
	if f.compAI.damageTo(c, playerFoe(enemy), 100) != 0 {
		t.Error("絕對屏障擋下所有傷害")
	}

	// 夜裡比較強的怪
	t.Cleanup(func() { world.SetGameTimeOffset(world.GameTimeNow().Hour()) })
	night := npcStrike{dice: 1, str: 200, night: true}
	world.SetGameTimeOffset(12)
	day := night.damage(0)
	world.SetGameTimeOffset(23)
	if got := night.damage(0); got != day*11/10 {
		t.Errorf("夜裡多一成 白天 %d 夜裡 %d", day, got)
	}

	// 主人不在時打倒會變身的怪
	f.mob.Behavior.TransformID = 45005
	f.deps.World.RemovePlayer(f.owner.SessionID)
	f.compAI.hitNpc(c, f.mob, f.mob.HP, nil)
	if f.mob.Dead || f.mob.NpcID != 45005 {
		t.Errorf("要變身繼續打 dead=%v id=%d", f.mob.Dead, f.mob.NpcID)
	}
	f.drain()
}

func TestSightOfOwnerlessCompanion(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	doll := &world.DollInfo{ID: world.NextNpcID(), OwnerCharID: 404, X: p.X, Y: p.Y, MapID: p.MapID}
	w.deps.World.AddDoll(doll)
	(&sight{world: w.deps.World, still: map[int32]struct{}{}}).refresh(p)
	if _, seen := p.Known.Dolls[doll.ID]; !seen {
		t.Error("主人剛離線，娃娃還是看得到")
	}
	w.drain()
}

func TestRestartNextToDoor(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	p.TombEffectID = 0
	death := w.deps.Death.(*DeathSystem)
	death.spawnPlayerTomb(p)
	first := p.TombEffectID
	death.spawnPlayerTomb(p) // 又倒下一次：舊的墓碑要清掉
	if first == p.TombEffectID || w.deps.World.GetGroundEffect(first) != nil {
		t.Error("一個人只有一個墓碑")
	}
	p.Dead, p.HP = true, 0
	death.ProcessRestart(p.Session, p)
	w.deps.World.AddDoor(&world.DoorInfo{ID: world.NextDoorID(), X: p.X + 1, Y: p.Y, MapID: p.MapID})
	w.drain()
	w.place(p, sweepX, sweepY)
	p.Dead, p.HP = true, 0
	death.ProcessRestart(p.Session, p)
	if len(p.Known.Doors) == 0 {
		t.Error("復活後要看到旁邊的門")
	}
	w.drain()
	if !mapDeathPenaltyEnabled(32000, w.deps) {
		t.Error("沒有資料的地圖照樣有死亡懲罰")
	}
}

func TestMagicOnGate(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	door := &world.DoorInfo{ID: world.NextDoorID(), X: duelX + 1, Y: duelY, MapID: sweepMap, HP: 100000, MaxHP: 100000}
	d.deps.World.AddDoor(door)
	blast := *d.deps.Skills.Get(25)
	blast.CastGfx, blast.Area, blast.Through = 0, 3, true
	d.skill.executeAttackSkillOnGate(d.caster.Session, d.caster, &blast, door)
	if door.HP >= 100000 {
		t.Error("範圍魔法也打得到城門")
	}
	d.drain()
}

func TestGMGivesWithoutCreator(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	gm := w.deps.GMCmd.(*GMCommandSystem)
	w.deps.ItemCreate = refuseItems{}
	gm.GiveItem(p.Session, p, itemPotion, 1, 0)
	if total(p, itemPotion) != 0 {
		t.Error("放不下就沒有")
	}
	w.deps.ItemCreate = nil
	gm.GiveGold(p.Session, p, 10)
	if total(p, world.AdenaItemID) != 10 {
		t.Error("第一筆金幣")
	}
	// 掉寶：同樣沒有建立器時直接放進背包，裝備未鑑定
	use := w.deps.ItemUse.(*ItemUseSystem)
	for range 2 {
		if !use.giveDropToPlayer(p, data.DropItem{ItemID: itemPotion}, 1) || !use.giveDropToPlayer(p, data.DropItem{ItemID: itemDagger}, 1) {
			t.Fatal("要拿得到")
		}
	}
	if total(p, itemPotion) != 2 || p.Inv.FindByItemID(itemDagger).Identified {
		t.Error("藥水疊在一起，匕首未鑑定")
	}
	w.drain()
}

func TestItemNamesAndOptions(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for enchant, want := range map[int8]string{0: "劍", 3: "+3 劍", -2: "-2 劍"} {
		if got := itemLogName(&world.InvItem{Name: "劍", EnchantLvl: enchant}); got != want {
			t.Errorf("%d → %s", enchant, got)
		}
	}
	for _, enchant := range []int8{3, -2} { // 丟到地上時名稱也要帶強化值
		it := give(t, w.deps, p, itemDagger, 1)
		it.EnchantLvl = enchant
		w.deps.ItemGround.DropItem(p.Session, p, it.ObjectID, 1)
	}
	found := map[string]bool{}
	for _, g := range w.deps.World.GetNearbyGroundItems(p.X, p.Y, p.MapID) {
		found[g.Name[:2]] = true
	}
	if !found["+3"] || !found["-2"] {
		t.Errorf("地上的名稱 %v", found)
	}
	w.drain()

	create := w.deps.ItemCreate.(*ItemCreateSystem)
	marked := false
	create.GiveItemWithOptions(p.Session, p, itemPotion, 1, ItemCreateOptions{BeforeSend: func(*world.InvItem) { marked = true }})
	if !marked {
		t.Error("可疊的道具也要先處理再通知")
	}
	if !checkBraveClassRestrict(1, "") {
		t.Error("沒有限制就是都可以")
	}
}

func TestPolyWandMisses(t *testing.T) {
	w := newFullWorld(t)
	p, other := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	use := w.deps.ItemUse.(*ItemUseSystem)
	mob := w.npc(t, 45008, p.X+1, p.Y)
	p.Level, mob.Level = 1, 99
	w.drain()
	use.polyNpcByWand(p.Session, p, mob, nil)
	if !hasServerMessage(drainSkillTestPackets(p.Session), 79) {
		t.Error("沒中要說沒有任何事情發生")
	}
	p.AddBuff(&world.ActiveBuff{SkillID: awakenAntharas, TicksLeft: 100})
	use.polyPlayerByWand(p.Session, p, p)
	if !hasServerMessage(drainSkillTestPackets(p.Session), 1384) {
		t.Error("覺醒中不能變身")
	}

	// 閃電魔杖打不到安全區裡的人
	edge := safetyEdge(t, w.deps.MapData)
	w.place(other, edge[0][0], edge[0][1])
	w.place(p, edge[1][0], edge[1][1])
	hp := other.HP
	wand := give(t, w.deps, p, 40007, 1)
	wand.ChargeCount = 5
	use.useLightningWand(p.Session, p, wand, other.CharID, int16(other.X), int16(other.Y))
	if other.HP != hp {
		t.Error("安全區裡不受傷")
	}
	w.drain()
}

func TestEquipOddStates(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	eq := w.deps.Equip.(*EquipSystem)
	helm := findWearable(t, w.deps.Items, "helm")
	it := give(t, w.deps, p, helm.ItemID, 1)
	it.Equipped, it.Bless = true, 1
	eq.EquipArmor(p.Session, p, it, helm) // 標記穿著、卻不在任何欄位
	if !it.Equipped {
		t.Error("不動作")
	}

	p.HasteItemEquipped = 2
	eq.applyHasteItemOnUnequip(p.Session, p)
	if p.HasteItemEquipped != 1 {
		t.Error("還有一件加速裝備")
	}

	sets, err := data.LoadArmorSetTable(yamlFile(t, `armor_sets:
  - { id: 1, name: 小套, items: [11, 12], poly_id: 100 }
  - { id: 2, name: 大套, items: [11, 12, 13], poly_id: 200 }
  - { id: 3, name: 缺一件, items: [11, 12, 99], poly_id: 300 }
`))
	if err != nil {
		t.Fatal(err)
	}
	w.deps.ArmorSets = sets
	for i, slot := range []world.EquipSlot{world.SlotHelm, world.SlotArmor, world.SlotGlove} {
		p.Equip.Set(slot, &world.InvItem{ObjectID: int32(100 + i), ItemID: int32(11 + i), Equipped: true})
	}
	p.ActiveSetID = 1
	if fresh, old := eq.updateArmorSetOnEquip(p, 13); fresh != 200 || old != 100 || p.ActiveSetID != 2 {
		t.Errorf("換成大套 新=%d 舊=%d", fresh, old)
	}
	only, err := data.LoadArmorSetTable(yamlFile(t, "armor_sets:\n  - { id: 3, name: 缺一件, items: [11, 12, 13, 99], poly_id: 300 }\n"))
	if err != nil {
		t.Fatal(err)
	}
	p.ActiveSetID = 0
	detectActiveArmorSet(p, only)
	if p.ActiveSetID != 0 {
		t.Error("少一件就不算")
	}
	w.drain()
}

func TestSceneLines(t *testing.T) {
	s, ws := newQuestWorldTestSystem(t, `
dungeons:
  - id: 999
    name: "對白"
    map_id: 999
    max_users: 4
    time_limit: -1
    rounds:
      - id: -1
        spawns:
          - { npc_id: 99001, count: 1, fixed: [100, 100] }
    scenes:
      - trigger: on_round_clear
        round: -1
        anchor_npc: 99001
        lines:
          - { speaker: npc, text: "好", delay_ms: 0 }
`)
	inst := world.NewQuestInstance(1, 999, 999, -1, false, 0)
	p := newQuestWorldTestPlayer(1, 100, 100, 999)
	p.SessionID, p.Session = 1, newSkillTestSession(t, 1)
	ws.AddPlayer(p)
	inst.AddPlayer(1)
	inst.AddPlayer(2) // 已經離線
	s.triggerDungeonScenes(inst, s.dungeons.Get(999), data.SceneTriggerOnRoundClear, 4, 1)
	heard := func(job world.SceneJob) int {
		s.broadcastSceneJob(inst, job)
		return len(drainSkillTestPackets(p.Session))
	}
	npc := world.SceneJob{Speaker: "npc", AnchorNpcID: 99001, Text: "好"}
	if heard(npc) != 0 {
		t.Error("說話的人不在就跳過")
	}
	mob := &world.NpcInfo{ID: 5, NpcID: 99001, Name: "守衛", MapID: 999}
	ws.AddNpc(mob)
	inst.AddNpc(mob.ID)
	if heard(npc) != 1 {
		t.Error("沒有名稱代號時用名字")
	}
	if heard(world.SceneJob{Speaker: "player", PlayerCharID: 2, Text: "是"}) != 0 || heard(world.SceneJob{Speaker: "旁白"}) != 0 {
		t.Error("離線的人與不認得的角色都不說話")
	}
}

// questLog 記下副本收到的死亡通知。
type questLog struct {
	handler.QuestWorldManager
	fallen []int32
}

func (q *questLog) OnNpcDeath(npc *world.NpcInfo) { q.fallen = append(q.fallen, npc.ID) }

func TestInstanceHearsMonsterDeaths(t *testing.T) {
	w := newFullWorld(t)
	log := &questLog{}
	w.deps.QuestWorld = log
	p := w.player(t, 1, "甲")
	mob := w.npc(t, 45008, p.X+1, p.Y)
	mob.ShowID = 9
	handleNpcDeath(mob, p, nil, w.deps)
	if len(log.fallen) != 1 || log.fallen[0] != mob.ID {
		t.Errorf("副本要知道 %v", log.fallen)
	}
	w.drain()
}

func TestRaceConditionsShown(t *testing.T) {
	s := &BugBearRaceSystem{runners: []*raceRunner{{nameID: "a", condition: 1}, {nameID: "b", condition: -1}, {nameID: "c"}}}
	if page := s.StatusPage(); len(page) != 9 || page[1] != "$368" || page[4] != "$370" || page[7] != "$610" {
		t.Errorf("%v", page)
	}
}

func TestPolyRaceLeavesOrders(t *testing.T) {
	w, s, p := newRace(t, 2)
	s.Join(p[0].Session, p[0])
	s.Leave(p[0])
	if len(s.orders) != 0 {
		t.Error("離線的人退出預約")
	}
	s.racers = []*polyRacer{{player: p[1], lap: 1}}
	w.deps.Polymorph.DoPoly(p[1], 3889, 0, data.PolyCauseMagic)
	s.finish()
	if p[1].TempCharGfx != 0 {
		t.Error("結束時要變回來")
	}
	w.drain()
}

func TestScriptLeftovers(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	r := &scriptRun{s: w.deps.NpcScript.(*NpcScriptSystem), sess: p.Session, player: p}
	if r.ScriptValue("charge", 999999) != 0 {
		t.Error("沒有道具就是 0 次")
	}
	p.TempCharGfx = 3889
	if r.ScriptValue("poly", 0) != 3889 {
		t.Error("要知道現在變成什麼")
	}
	r.aborted = true
	if r.nodes([]data.NpcScript{{}}, 0, false) != nil {
		t.Error("中止後不再往下做")
	}
	sword := give(t, w.deps, p, itemDagger, 1)
	sword.EnchantLvl = 7
	consumeSpare(p.Session, p, data.NpcScriptItem{ItemID: itemDagger, Amount: 2, Enchant: 7}, 1)
	if total(p, itemDagger) != 0 {
		t.Error("有幾把收幾把")
	}
	w.drain()
}

func TestElementalStoneAvoidsCrowd(t *testing.T) {
	w := newFullWorld(t)
	s := NewElementalStoneSystem(w.deps.World, w.deps)
	id := int32(1)
	for x := stoneX1 - 10; x <= stoneX2+10; x += 15 { // 整片都有人
		for y := stoneY1 - 10; y <= stoneY2+10; y += 15 {
			w.deps.World.AddPlayer(&world.PlayerInfo{SessionID: uint64(id), CharID: id, Name: "路人", X: x, Y: y, MapID: stoneMapID})
			id++
		}
	}
	for range 200 {
		s.place()
	}
	if len(s.stones) != 0 {
		t.Error("有人在旁邊就不放")
	}
	deps := *w.deps
	var err error
	deps.MapData, err = data.LoadMapData(yamlFile(t, "maps: []\n"), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	blocked := NewElementalStoneSystem(world.NewState(), &deps)
	if blocked.place(); len(blocked.stones) != 0 {
		t.Error("不能走的地方不放")
	}
}

// 精靈石只看玩家的畫面：斜角的畫面外照樣放。
func TestElementalStoneOffScreen(t *testing.T) {
	const x, y, size = 33000, 32300, 9
	w := newFullWorld(t)
	place := func(off int32) int { // 只有一小塊能走，玩家站在它的左上方斜角 off 格外
		dir := t.TempDir()
		tiles := strings.Repeat(strings.Repeat("3,", size-1)+"3\n", size)
		if err := os.WriteFile(filepath.Join(dir, "4.txt"), []byte(tiles), 0o644); err != nil {
			t.Fatal(err)
		}
		deps := *w.deps
		var err error
		if deps.MapData, err = data.LoadMapData(yamlFile(t, fmt.Sprintf("maps:\n  - { map_id: 4, name: patch, start_x: %d, end_x: %d, start_y: %d, end_y: %d }\n", x, x+size-1, y, y+size-1)), dir); err != nil {
			t.Fatal(err)
		}
		ws := world.NewState()
		ws.AddPlayer(&world.PlayerInfo{SessionID: 1, CharID: 1, Name: "路人", X: x - off, Y: y - off, MapID: stoneMapID})
		s := NewElementalStoneSystem(ws, &deps)
		for range 30000 { // 一小塊占整片的千分之一
			if s.place(); len(s.stones) > 0 {
				break
			}
		}
		return len(s.stones)
	}
	if place(12) != 1 {
		t.Error("在畫面外，應該放得下")
	}
	if place(0) != 0 {
		t.Error("在畫面上，不該放")
	}
}

func TestMonsterSkillDefaults(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	mob := w.npc(t, 45008, p.X+1, p.Y)
	if mobSkillCost(w.deps, mob.NpcID, scripting.AICommand{SkillID: 999999}) != 0 {
		t.Error("沒有這個技能就不用魔力")
	}
	w.drain()
	const curse = 47 // 弱化術
	if !w.npcAI.executeNpcAreaDebuffLikeJava(mob, curse, 0, 0, 0) || !hasOpcodePacket(drainSkillTestPackets(p.Session), packet.S_OPCODE_ACTION) {
		t.Error("沒指定動作就用技能的動作")
	}
	mob.HP, mob.MaxHP = 40, 100
	if tamingBonus(mob) != 120 {
		t.Error("血剩不到一半比較好馴服")
	}
}

func TestTradeRefusesItemInUse(t *testing.T) {
	f := newPetFlow(t)
	_, collar := f.adopt(t, highWolf)
	other := f.player(t, 2, "乙")
	openTrade(f.deps.Trade.(*TradeSystem), f.owner, other)
	f.drain()
	f.deps.Trade.AddItem(f.owner.Session, f.owner, collar.ObjectID, 1)
	if !hasServerMessage(drainSkillTestPackets(f.owner.Session), 1187) {
		t.Error("寵物在外面時項圈不能交易")
	}
}

func TestDragonLairNumber(t *testing.T) {
	f := newDragonField(t)
	if f.sys.runAt(sweepMap) != nil {
		t.Error("一般地圖沒有龍")
	}
}

// 沒有地圖資料時找不到別的地方，留在原地。
func TestRandomTeleportWithoutMaps(t *testing.T) {
	x, y := randomTeleportPoint(&handler.Deps{}, &world.PlayerInfo{X: 5, Y: 6})
	if x != 5 || y != 6 {
		t.Errorf("到了 (%d,%d)", x, y)
	}
}
