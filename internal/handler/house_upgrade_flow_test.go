package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// 購買地下盟屋只有盟主付得起 500 萬時才扣款，且只扣一次；資料庫故障時不扣款。
func TestHouseBasementPurchaseChargesOnce(t *testing.T) {
	e := newEstate(t)
	lord := e.lord(t, 1, "屋主", houseID, upgradeFee-1)
	upgrade := func(p *world.PlayerInfo) { e.act(p, keeperObj, "upgrade") }
	gold := func() int32 { return total(lord, world.AdenaItemID) }

	upgrade(lord) // 金幣不足
	if gold() != upgradeFee-1 {
		t.Fatalf("金幣不足卻扣款：%d", gold())
	}
	give(t, e.deps, lord, world.AdenaItemID, upgradeFee*2+1)
	before := gold()

	lord.ClassType = 3 // 非王族
	upgrade(lord)
	lord.ClassType = 0
	clan := e.deps.World.Clans.GetClan(lord.ClanID)
	clan.HasHouse = 0
	upgrade(lord)
	clan.HasHouse = houseID + 1 // 別人家的管家
	upgrade(lord)
	clan.HasHouse = houseID
	upgrade(e.lord(t, 2, "路人", 0, 0))
	repo := e.deps.HouseRepo
	e.deps.HouseRepo = nil
	upgrade(lord)
	e.deps.HouseRepo = persist.NewHouseRepo(closedDB(t))
	upgrade(lord)
	e.deps.HouseRepo = repo
	if gold() != before {
		t.Fatalf("拒絕的情況不可扣款：%d → %d", before, gold())
	}

	upgrade(lord)
	if gold() != before-upgradeFee {
		t.Fatalf("購買後金幣=%d，應扣 %d", gold(), upgradeFee)
	}
	upgrade(lord)
	if gold() != before-upgradeFee {
		t.Errorf("重複購買不可再扣款：%d", gold())
	}
}
