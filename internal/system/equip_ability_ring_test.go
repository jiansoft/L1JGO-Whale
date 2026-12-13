package system

import (
	"bytes"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func countAbilityPackets(packets [][]byte, abilityType byte, equipped bool) int {
	var flag byte
	if equipped {
		flag = 1
	}
	want := []byte{packet.S_OPCODE_ABILITY, abilityType, flag, 0, 0, 0}
	n := 0
	for _, pkt := range packets {
		if len(pkt) >= len(want) && bytes.Equal(pkt[:len(want)], want) {
			n++
		}
	}
	return n
}

func hasAbilityPacket(packets [][]byte, abilityType byte, equipped bool) bool {
	return countAbilityPackets(packets, abilityType, equipped) > 0
}

func TestControlRingEquipAndUnequipSendsSAbilityLikeJava(t *testing.T) {
	items, err := data.LoadItemTable("../../data/yaml/weapon_list.yaml", "../../data/yaml/armor_list.yaml", "../../data/yaml/etcitem_list.yaml")
	if err != nil {
		t.Fatalf("載入物品 YAML 失敗: %v", err)
	}
	cases := []struct {
		name        string
		itemID      int32
		abilityType byte
	}{
		{name: "傳送控制戒指", itemID: 20288, abilityType: 1},
		{name: "變形控制戒指", itemID: 20281, abilityType: 2},
		{name: "召喚控制戒指", itemID: 20284, abilityType: 5},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			info := items.Get(tc.itemID)
			if info == nil {
				t.Fatalf("物品表缺少 %s (%d)", tc.name, tc.itemID)
			}
			ws := world.NewState()
			player := addSkillTestPlayer(ws, &world.PlayerInfo{
				SessionID: 1,
				Session:   newSkillTestSession(t, 1),
				CharID:    1001,
				Name:      "ring-player",
				X:         100,
				Y:         100,
				MapID:     4,
				ClassType: 3, // 法師（三枚控制戒指皆可裝備）
			})
			equip := NewEquipSystem(&handler.Deps{
				World: ws,
				Items: items,
				Log:   zap.NewNop(),
			})

			ring := &world.InvItem{ObjectID: 6001, ItemID: tc.itemID, Name: info.Name, Bless: 1}
			equip.EquipArmor(player.Session, player, ring, info)
			pkts := drainSkillTestPackets(player.Session)
			if !hasAbilityPacket(pkts, tc.abilityType, true) {
				t.Fatalf("裝備 %s 應送 S_Ability(type=%d, true)", tc.name, tc.abilityType)
			}

			slot := equip.FindEquippedSlot(player, ring)
			if slot == world.SlotNone {
				t.Fatalf("裝備 %s 後找不到對應欄位", tc.name)
			}
			equip.UnequipSlot(player.Session, player, slot)
			pkts = drainSkillTestPackets(player.Session)
			if !hasAbilityPacket(pkts, tc.abilityType, false) {
				t.Fatalf("卸下 %s 應送 S_Ability(type=%d, false)", tc.name, tc.abilityType)
			}
		})
	}
}

func TestControlRingDuplicateAndLoginRestore(t *testing.T) {
	items, err := data.LoadItemTable("../../data/yaml/weapon_list.yaml", "../../data/yaml/armor_list.yaml", "../../data/yaml/etcitem_list.yaml")
	if err != nil {
		t.Fatalf("載入物品 YAML 失敗: %v", err)
	}
	info := items.Get(20288)
	if info == nil {
		t.Fatal("物品表缺少傳送控制戒指 20288")
	}

	ws := world.NewState()
	player := addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 1,
		Session:   newSkillTestSession(t, 1),
		CharID:    1002,
		Name:      "dual-tele-ring",
		X:         100,
		Y:         100,
		MapID:     4,
		ClassType: 1,
	})
	equip := NewEquipSystem(&handler.Deps{
		World: ws,
		Items: items,
		Log:   zap.NewNop(),
	})

	ring1 := &world.InvItem{ObjectID: 6011, ItemID: 20288, Name: info.Name, Bless: 1}
	ring2 := &world.InvItem{ObjectID: 6012, ItemID: 20288, Name: info.Name, Bless: 1}
	equip.EquipArmor(player.Session, player, ring1, info)
	_ = drainSkillTestPackets(player.Session)
	equip.EquipArmor(player.Session, player, ring2, info)
	_ = drainSkillTestPackets(player.Session)

	// 登入還原時，兩枚相同控制戒指只送一次 S_Ability(1, true)
	equip.SendEquipList(player.Session, player)
	pkts := drainSkillTestPackets(player.Session)
	if got := countAbilityPackets(pkts, 1, true); got != 1 {
		t.Fatalf("登入還原 S_Ability(1, true) 次數 = %d，want 1", got)
	}

	// 卸下第一枚時，另一枚仍在身上，不可送出關閉封包
	equip.UnequipSlot(player.Session, player, world.SlotRing1)
	pkts = drainSkillTestPackets(player.Session)
	if hasAbilityPacket(pkts, 1, false) {
		t.Fatal("仍裝備另一枚傳送控制戒指時，不應送 S_Ability(1, false)")
	}

	// 卸下最後一枚後，才送出關閉封包
	equip.UnequipSlot(player.Session, player, world.SlotRing2)
	pkts = drainSkillTestPackets(player.Session)
	if !hasAbilityPacket(pkts, 1, false) {
		t.Fatal("卸下最後一枚傳送控制戒指後，應送 S_Ability(1, false)")
	}
}
