package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 沒有城堡資料（尚未載入或設定缺漏）時，攻城相關操作要安全略過。
func TestCastleSystemWithoutCastleData(t *testing.T) {
	s := &CastleSystem{deps: &handler.Deps{}, castles: map[int32]*handler.CastleInfo{}}
	npc := &world.NpcInfo{}
	player := &world.PlayerInfo{}

	s.refreshOwnerClans()
	s.teleportNonClanPlayers(1, &handler.CastleInfo{})
	s.repairCastleGates(1)
	s.SpawnWarFlags(1)
	s.ClearWarFlags(1)
	s.SpawnCatapults(1)
	s.ClearCatapults(1)
	if s.GetCastleIDByNpcLocation(1, 1, 4) != 0 || s.getCastleIDByTower(npc) != 0 {
		t.Error("沒有城堡資料不屬於任何城堡")
	}
	if s.CheckInWarArea(1, 1, 1, 4) || s.isInAnyCastleWarArea(player) || s.CanDamageCatapult(player, npc) {
		t.Error("沒有城堡資料不在攻城範圍")
	}
}

func TestSmallPureHelpers(t *testing.T) {
	for in, want := range map[int]string{0: "0", 7: "7", 1203: "1203", -45: "-45"} {
		if got := itoa(in); got != want {
			t.Errorf("itoa(%d)=%q，要 %q", in, got, want)
		}
	}
	if msToQuestWorldTicks(0) != 0 || msToQuestWorldTicks(-5) != 0 || msToQuestWorldTicks(1) != 1 {
		t.Error("0 毫秒不排程，正數至少一個 tick")
	}
	if msToQuestWorldTicks(10000) <= msToQuestWorldTicks(1000) {
		t.Error("毫秒越多 tick 越多")
	}
}
