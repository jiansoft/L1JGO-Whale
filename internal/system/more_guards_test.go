package system

import (
	gonet "net"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func TestEquipAndDoorGuardsWithoutWorld(t *testing.T) {
	e := &EquipSystem{deps: &handler.Deps{}}
	p := &world.PlayerInfo{}
	e.sendWeaponBraveClearToAll(p)
	e.sendHasteItemSpeedToAll(nil, p, 1, 10)
	(&EquipSystem{}).sendWeaponBraveClearToAll(p)

	d := &DragonDoorSystem{deps: &handler.Deps{}}
	d.SpawnKeeper(nil, p, 1)
	a, b, c := d.GetAvailableCounts()
	if a < 0 || b < 0 || c < 0 {
		t.Errorf("可用數量不可為負：%d %d %d", a, b, c)
	}
}

func TestCompanionHpMeterRatio(t *testing.T) {
	client, server := gonet.Pipe()
	defer client.Close()
	defer server.Close()
	sess := net.NewSession(server, 1, 4, 16, 0, zap.NewNop())
	// 血量超過上限、上限為零都不可 panic
	sendCompanionHpMeter(sess, 1, 500, 100)
	sendCompanionHpMeter(sess, 1, 5, 0)
	sendCompanionHpMeter(sess, 1, 50, 100)
}

// 裝備的武器在道具表裡找不到時，不附魔、不反擊傷害。
func TestUnknownEquippedWeaponIsRejected(t *testing.T) {
	p := &world.PlayerInfo{}
	p.Equip.Set(world.SlotWeapon, &world.InvItem{ItemID: 987654321})
	if fireBlessWeaponAllowed(p, &data.ItemTable{}) {
		t.Error("道具表沒有的武器不可附魔")
	}
	pvp := &PvPSystem{deps: &handler.Deps{Items: &data.ItemTable{}}}
	if got := pvp.calcCounterBarrierDmg(p); got != 0 {
		t.Errorf("道具表沒有的武器反擊傷害 %d，要 0", got)
	}
}

func TestCatapultSilenceExpiry(t *testing.T) {
	p := &world.PlayerInfo{Silenced: true, CatapultSilenceEnd: 1}
	TickCatapultSilence(p)
	if p.Silenced || p.CatapultSilenceEnd != 0 {
		t.Fatalf("到期要解除沉默：%v/%d", p.Silenced, p.CatapultSilenceEnd)
	}
	poisoned := &world.PlayerInfo{Silenced: true, CatapultSilenceEnd: 1, PoisonType: 2}
	TickCatapultSilence(poisoned)
	if !poisoned.Silenced {
		t.Fatal("沉默毒中不可因砲彈到期而解除沉默")
	}
	pending := &world.PlayerInfo{Silenced: true, CatapultSilenceEnd: 1 << 60}
	TickCatapultSilence(pending)
	if !pending.Silenced {
		t.Fatal("尚未到期不解除")
	}
}
