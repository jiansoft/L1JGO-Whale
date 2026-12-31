package system

// 自動存檔失敗、擊殺公告、造屍、瞬移限制、寵物比賽場地與換裝。

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 資料庫故障時自動存檔失敗，髒旗標必須保留以便下次重試。
func TestAutoSaveFailureKeepsPlayerDirty(t *testing.T) {
	w := newFullWorld(t)
	db := closedDB(t)
	s := NewPersistenceSystem(w.deps.World, persist.NewCharacterRepo(db), persist.NewItemRepo(db), persist.NewBuffRepo(db), persist.NewWALRepo(db), zap.NewNop(), 1)
	p := w.player(t, 1, "甲")
	give(t, w.deps, p, 40010, 3)
	p.Dirty = true
	p.MapTimeUsed = map[int]int{53: 1}
	p.ActiveBuffs = map[int32]*world.ActiveBuff{4: activeBuff(4, 500)}
	s.SaveAllPlayers()
	if !p.Dirty {
		t.Fatal("存檔失敗後不可清掉髒旗標")
	}
}

func TestKillBroadcastRespectsMinimumLevel(t *testing.T) {
	w := newFullWorld(t)
	killer, victim := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	s := w.deps.Death.(*DeathSystem)
	victim.Level = 50
	for _, c := range []struct{ min, want int }{{0, 0}, {60, 0}, {10, 1}} {
		w.deps.Config.Gameplay.KillMessageLevel = c.min
		for _, armed := range []bool{false, true} {
			killer.Equip = world.Equipment{}
			if armed {
				sword := give(t, w.deps, killer, 35, 1)
				sword.EnchantLvl = 7
				killer.Equip.Set(world.SlotWeapon, sword)
			}
			w.drain()
			s.broadcastKillMessage(killer, victim)
			victim.Session.FlushOutput()
			if got := victim.Session.OutQueue.Len(); got != c.want {
				t.Fatalf("門檻 %d：公告 %d 次", c.min, got)
			}
		}
	}
}

// 造屍術依職業與等級決定殭屍，魅力不足時不生成。
func TestCreateZombieByClassAndCharisma(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	s := NewSummonSystem(w.deps)
	skill := w.deps.Skills.Get(41)
	made := 0
	for _, c := range []struct{ class, level, cha int16 }{{2, 20, 60}, {2, 60, 60}, {3, 10, 60}, {3, 30, 60}, {3, 70, 60}, {1, 50, 60}, {1, 50, 1}} {
		resetPlayer(p, c.class)
		p.Level, p.Cha = c.level, c.cha
		corpse := w.npc(t, 45005, p.X+1, p.Y)
		corpse.Dead, corpse.DeleteTimer = true, 50
		before := len(w.deps.World.GetSummonsByOwner(p.CharID))
		s.ExecuteCreateZombie(p.Session, p, skill, corpse.ID)
		after := len(w.deps.World.GetSummonsByOwner(p.CharID))
		if c.cha == 1 && after != before {
			t.Fatal("魅力不足不可造屍")
		}
		made += after - before
		for _, sum := range w.deps.World.GetSummonsByOwner(p.CharID) {
			w.deps.World.RemoveSummon(sum.ID)
		}
		w.drain()
	}
	if made == 0 {
		t.Fatal("沒有造出任何殭屍")
	}
}

func TestTeleportToMotherBlockedByBindings(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	s := w.skill
	for _, buff := range []int32{4000, 192} {
		p.ActiveBuffs = map[int32]*world.ActiveBuff{buff: activeBuff(buff, 100)}
		if !s.teleportToMatherBlockedBeforeConsume(p.Session, p) {
			t.Fatalf("buff %d 應阻擋瞬移", buff)
		}
	}
	p.ActiveBuffs = nil
	blocked := false
	for mapID := int16(0); mapID < 2000 && !blocked; mapID++ {
		if info := w.deps.MapData.GetInfo(mapID); info != nil && !info.Escapable {
			p.MapID = mapID
			blocked = s.teleportToMatherBlockedBeforeConsume(p.Session, p)
		}
	}
	if !blocked {
		t.Fatal("不可逃脫的地圖應阻擋")
	}
}

// 比賽場地狀態依雙方是否仍在場內決定，沒人時釋放場地。
func TestPetMatchSlotStatusFollowsPlayers(t *testing.T) {
	w := newFullWorld(t)
	a, b := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	s := w.deps.PetMatch.(*PetMatchSystem)
	arena := petMatchMapIDs[0]
	for _, c := range []struct {
		pc1, pc2 int32
		in1, in2 bool
		want     int
	}{
		{0, 0, false, false, pmStatusNone},
		{0, b.CharID, false, true, pmStatusReady2},
		{0, b.CharID, false, false, pmStatusNone},
		{a.CharID, 0, true, false, pmStatusReady1},
		{a.CharID, 0, false, false, pmStatusNone},
		{a.CharID, b.CharID, true, true, pmStatusPlaying},
		{a.CharID, b.CharID, true, false, pmStatusReady1},
		{a.CharID, b.CharID, false, true, pmStatusReady2},
		{a.CharID, b.CharID, false, false, pmStatusNone},
	} {
		a.MapID, b.MapID = 4, 4
		if c.in1 {
			a.MapID = arena
		}
		if c.in2 {
			b.MapID = arena
		}
		s.slots[0] = PetMatchSlot{Pc1CharID: c.pc1, Pc2CharID: c.pc2}
		if got := s.getSlotStatus(0); got != c.want {
			t.Fatalf("%+v：狀態 %d", c, got)
		}
	}
}

// 受詛咒的裝備不能靠換穿同部位的另一件，或先封印再點一次來脫下（Java 看的是道具原始資料）。
func TestCursedEquipmentStaysOn(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	eq := w.deps.Equip.(*EquipSystem)
	resetPlayer(p, 0)
	p.Level = 90
	for _, typ := range []string{"sword", "helm", "armor", "cloak", "boots", "glove", "amulet", "belt"} {
		t.Run(typ, func(t *testing.T) {
			info := findWearable(t, w.deps.Items, typ)
			use := func(it *world.InvItem) {
				if info.Category == data.CategoryWeapon {
					eq.EquipWeapon(p.Session, p, it, info)
				} else {
					eq.EquipArmor(p.Session, p, it, info)
				}
				w.drain()
			}
			worn, other := give(t, w.deps, p, info.ItemID, 1), give(t, w.deps, p, info.ItemID, 1)
			use(worn)
			for _, bless := range []byte{2, 130} { // 130 = 封印中的詛咒裝備
				worn.Bless = bless
				use(other)
				use(worn)
				if !worn.Equipped || other.Equipped {
					t.Fatalf("祝福值 %d：原本的穿著=%v，新的穿著=%v", bless, worn.Equipped, other.Equipped)
				}
			}
			worn.Bless = 1
			use(other)
			if worn.Equipped || !other.Equipped {
				t.Fatal("沒有詛咒時應能直接換穿")
			}
			use(other)
		})
	}
}

// 詛咒武器不可脫下；雙手武器會卸下盾牌。
func TestEquipCursedAndTwoHanded(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	eq := w.deps.Equip.(*EquipSystem)
	resetPlayer(p, 1)
	p.Level = 99
	var shield, twoHand *data.ItemInfo
	for id := int32(1); id < 410000 && (shield == nil || twoHand == nil); id++ {
		info := w.deps.Items.Get(id)
		if info == nil {
			continue
		}
		if shield == nil && info.Type == "shield" {
			shield = info
		}
		if twoHand == nil && info.Category == data.CategoryWeapon && world.IsTwoHanded(info.Type) {
			twoHand = info
		}
	}
	sword := give(t, w.deps, p, 35, 1)
	eq.EquipWeapon(p.Session, p, sword, w.deps.Items.Get(35))
	sword.Bless = 2
	eq.EquipWeapon(p.Session, p, sword, w.deps.Items.Get(35))
	if p.Equip.Weapon() != sword {
		t.Fatal("詛咒武器不可脫下")
	}
	sword.Bless = 1
	eq.EquipWeapon(p.Session, p, sword, w.deps.Items.Get(35))
	guard := give(t, w.deps, p, shield.ItemID, 1)
	eq.EquipArmor(p.Session, p, guard, shield)
	two := give(t, w.deps, p, twoHand.ItemID, 1)
	eq.EquipWeapon(p.Session, p, two, twoHand)
	if p.Equip.Weapon() == two && (p.Equip.Get(world.SlotShield) != nil || guard.Equipped) {
		t.Fatal("雙手武器應卸下盾牌")
	}
}
