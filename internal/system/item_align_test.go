package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 安全強化值為負的裝備不能強化：不消耗卷軸、裝備不變。防具以前會在計算機率時除以零。
func TestEnchantScrollRefusesUnenchantableGear(t *testing.T) {
	const cursedArmorScroll, cursedWeaponScroll int32 = 240074, 240087
	deps := newFlowDeps(t)
	deps.Scripting = scripting.NewEngine(zap.NewNop())
	s := &ItemUseSystem{deps: deps}

	tests := []struct {
		name           string
		scroll, target int32
	}{
		{"戒指", scrollArmor, 20289},
		{"耳環", scrollArmor, 20461},
		{"不能強化的盔甲", scrollArmor, 20092},
		{"詛咒卷軸用在戒指", cursedArmorScroll, 20289},
		{"不能強化的武器", scrollWeapon, 65},
		{"詛咒卷軸用在武器", cursedWeaponScroll, 65},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, sess := newFlowPlayer(t, deps, int32(i+1), "甲")
			target := give(t, deps, p, tt.target, 1)
			scroll := give(t, deps, p, tt.scroll, 1)
			if safe := deps.Items.Get(tt.target).SafeEnchant; safe >= 0 {
				t.Fatalf("測試前提：安全值應為負，實際 %d", safe)
			}
			s.EnchantItem(sess, dwords(target.ObjectID), p, scroll, deps.Items.Get(tt.scroll))
			if p.Inv.FindByObjectID(target.ObjectID) == nil || target.EnchantLvl != 0 || total(p, tt.scroll) != 1 {
				t.Errorf("裝備與卷軸都不該變動 強化=%d 卷軸=%d", target.EnchantLvl, total(p, tt.scroll))
			}
		})
	}
}

// 飾品強化卷軸只看飾品等級，不受安全強化值影響（Java 註解掉了那個檢查）。
func TestAccessoryScrollStillWorksOnRings(t *testing.T) {
	deps := newFlowDeps(t)
	s := &ItemUseSystem{deps: deps}
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	old := accessoryRoll
	accessoryRoll = func() int { return 1 }
	t.Cleanup(func() { accessoryRoll = old })

	ring := give(t, deps, p, 20289, 1)
	scroll := give(t, deps, p, accessoryEnchantScroll, 1)
	s.EnchantItem(sess, dwords(ring.ObjectID), p, scroll, deps.Items.Get(accessoryEnchantScroll))
	if ring.EnchantLvl != 1 {
		t.Fatalf("深淵戒指應可用飾品強化卷軸 強化=%d", ring.EnchantLvl)
	}
}

// 不可交易的道具不能存進血盟與個人倉庫（都能轉給別的角色）；封印的只有血盟倉庫不收。
func TestClanWarehouseRefusesUntradeable(t *testing.T) {
	const untradeable, tradeable int32 = 20031, 20117
	s, deps := newWarehouseFlow(t)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	clan := newFlowClan(t, deps, p)

	bound := give(t, deps, p, untradeable, 1)
	sealed := give(t, deps, p, tradeable, 1)
	sealed.Bless = 129
	normal := give(t, deps, p, tradeable, 1)
	s.HandleWarehouseOp(sess, dwords(bound.ObjectID, 1, sealed.ObjectID, 1, normal.ObjectID, 1), opClanDeposit, 3, p)

	rows := stored(t, deps, clan.ClanName, handler.WhTypeClan)
	if len(rows[untradeable]) != 0 || len(rows[tradeable]) != 1 {
		t.Fatalf("血盟倉庫只該有一件可交易的道具 db=%v", rows)
	}
	if total(p, untradeable) != 1 || total(p, tradeable) != 1 {
		t.Fatalf("被拒絕的道具應留在背包 不可交易=%d 封印=%d", total(p, untradeable), total(p, tradeable))
	}

	s.HandleWarehouseOp(sess, dwords(bound.ObjectID, 1, sealed.ObjectID, 1), opDeposit, 2, p)
	if rows := stored(t, deps, p.Session.AccountName, handler.WhTypePersonal); len(rows[untradeable]) != 0 || len(rows[tradeable]) != 1 {
		t.Fatalf("個人倉庫只該收下封印的那一件 db=%v", rows)
	}
}

// 反王頭盔只有王族能戴；對齊前就戴著的其他職業不會被強制脫下，但脫掉後就戴不回去。
func TestClassLimitedArmorKeepsWornPiece(t *testing.T) {
	const kingHelm int32 = 20024
	const royal, knight int16 = 0, 1
	deps := newFlowDeps(t)
	s := NewEquipSystem(deps)
	info := deps.Items.Get(kingHelm)

	king, sk := newFlowPlayer(t, deps, 1, "王族")
	king.ClassType, king.Level = royal, 60
	helm := give(t, deps, king, kingHelm, 1)
	if s.EquipArmor(sk, king, helm, info); !helm.Equipped {
		t.Fatal("王族應能戴反王頭盔")
	}

	p, sess := newFlowPlayer(t, deps, 2, "騎士")
	p.ClassType, p.Level = knight, 60
	worn := give(t, deps, p, kingHelm, 1)
	worn.Equipped = true
	p.Equip.Set(world.SlotHelm, worn)
	s.InitEquipStats(p)
	if !worn.Equipped || p.Equip.Get(world.SlotHelm) != worn {
		t.Fatal("登入時不該強制脫下已穿的裝備")
	}
	s.EquipArmor(sess, p, worn, info) // 脫下
	if worn.Equipped {
		t.Fatal("應可脫下")
	}
	if s.EquipArmor(sess, p, worn, info); worn.Equipped {
		t.Fatal("騎士脫下後不該再戴得回去")
	}
}
