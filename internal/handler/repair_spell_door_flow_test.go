package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 修理武器：要在 NPC 旁、真的有損壞、必須是武器、付得起錢。
func TestRepairWeaponAtNpc(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	npc := addNpc(t, deps, 70017, 33000, 33000)
	p.X, p.Y, p.MapID = 33001, 33001, 4
	if info := deps.Items.Get(9); info == nil || info.Category != data.CategoryWeapon {
		t.Skip("道具 9 不是武器")
	}
	weapon := give(t, deps, p, 9, 1)
	potion := give(t, deps, p, 40010, 1)
	repair := func(objID, npcID int32) { handler.HandleSelectList(sess, request(objID, npcID), deps); drain(sess) }

	weapon.Durability = 3
	repair(weapon.ObjectID, npc.ID) // 沒錢
	if weapon.Durability != 3 {
		t.Fatal("沒錢不應修好")
	}
	give(t, deps, p, world.AdenaItemID, 10000)
	repair(weapon.ObjectID, 0)      // 個人商店，不處理
	repair(weapon.ObjectID, 999999) // NPC 不存在
	repair(potion.ObjectID, npc.ID) // 不是武器
	repair(-1, npc.ID)              // 道具不存在
	p.X = 33100
	repair(weapon.ObjectID, npc.ID) // 太遠
	if weapon.Durability != 3 {
		t.Fatal("條件不符不應修理")
	}
	potion.Durability = 1
	repair(potion.ObjectID, npc.ID)
	p.X = 33001
	repair(weapon.ObjectID, npc.ID)
	if weapon.Durability != 0 || total(p, world.AdenaItemID) != 10000-3*int32(deps.Config.Gameplay.RepairCostPerDurability) {
		t.Fatalf("修好後耐久=%d 金幣=%d", weapon.Durability, total(p, world.AdenaItemID))
	}
}

// 魔法商店：只收能學又還沒學的魔法，錢不夠不學。
func TestBuyableSpells(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.ClassType, p.Level = 3, 50
	buy := func(ids ...int32) {
		values := []any{uint16(len(ids))}
		for _, id := range ids {
			values = append(values, id)
		}
		handler.HandleBuyableSpell(sess, request(values...), deps)
		drain(sess)
	}
	buy()
	buy(0)
	buy(1, 2)
	if len(p.KnownSpells) != 0 {
		t.Fatal("沒錢不應學到")
	}
	give(t, deps, p, world.AdenaItemID, 10_000_000)
	p.KnownSpells = []int32{1}
	buy(1, 2, 999999, 200)
	if len(p.KnownSpells) != 2 || p.KnownSpells[1] != 2 {
		t.Fatalf("學到的魔法=%v", p.KnownSpells)
	}
	buy(1)
	p.ClassType = 99
	buy(3)
	if len(p.KnownSpells) != 2 {
		t.Fatal("沒有魔法表的職業不能學")
	}
}

// 開門：公共門可開關；已毀壞或有看門人的門不能動。
func TestOpenDoors(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	door := &world.DoorInfo{ID: 9_100_001, X: p.X + 1, Y: p.Y, MapID: p.MapID, OpenStatus: world.DoorActionClose}
	keeper := &world.DoorInfo{ID: 9_100_002, X: p.X + 2, Y: p.Y, MapID: p.MapID, OpenStatus: world.DoorActionClose, KeeperID: 1}
	deps.World.AddDoor(door)
	deps.World.AddDoor(keeper)
	open := func(id int32) { handler.HandleOpen(sess, request(uint16(0), uint16(0), id), deps); drain(sess) }

	open(door.ID)
	if door.OpenStatus != world.DoorActionOpen {
		t.Fatal("門應打開")
	}
	open(door.ID)
	if door.OpenStatus != world.DoorActionClose {
		t.Fatal("門應關上")
	}
	open(keeper.ID)
	open(12345)
	door.Dead = true
	open(door.ID)
	if keeper.OpenStatus != world.DoorActionClose || door.OpenStatus != world.DoorActionClose {
		t.Fatal("有看門人或已毀壞的門不能開")
	}

	// 找一間真實存在於 house_list 的住宅與管家，驗證無血盟/非屋主/屋主開門權限。
	var keeperID, houseID int32
	for id := int32(50600); id <= 50700; id++ {
		if loc := deps.Houses.GetByKeeper(id); loc != nil {
			keeperID = id
			houseID = loc.HouseID
			break
		}
	}
	if keeperID != 0 {
		hdoor := &world.DoorInfo{ID: 9_200_001, X: p.X + 3, Y: p.Y, MapID: p.MapID, OpenStatus: world.DoorActionClose, KeeperID: keeperID}
		deps.World.AddDoor(hdoor)
		open(hdoor.ID)
		if hdoor.OpenStatus != world.DoorActionClose {
			t.Fatal("無血盟不應開啟小屋門")
		}
		deps.World.Clans.AddClan(&world.ClanInfo{ClanID: 77, ClanName: "H", LeaderID: p.CharID, HasHouse: houseID + 1})
		p.ClanID = 77
		open(hdoor.ID)
		if hdoor.OpenStatus != world.DoorActionClose {
			t.Fatal("非屋主血盟不應開啟小屋門")
		}
		deps.World.Clans.GetClan(77).HasHouse = houseID
		open(hdoor.ID)
		if hdoor.OpenStatus != world.DoorActionOpen {
			t.Fatal("屋主血盟應可開啟小屋門")
		}
	}
}
