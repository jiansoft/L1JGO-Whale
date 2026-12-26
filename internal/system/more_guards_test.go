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
	e.sendHasteItemSpeedToAll(nil, p, 1, 10)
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

// 裝備的武器在道具表裡找不到時，沒有反擊傷害。
func TestUnknownEquippedWeaponIsRejected(t *testing.T) {
	p := &world.PlayerInfo{}
	p.Equip.Set(world.SlotWeapon, &world.InvItem{ItemID: 987654321})
	pvp := &PvPSystem{deps: &handler.Deps{Items: &data.ItemTable{}}}
	if got := pvp.calcCounterBarrierDmg(p); got != 0 {
		t.Errorf("道具表沒有的武器反擊傷害 %d，要 0", got)
	}
}
