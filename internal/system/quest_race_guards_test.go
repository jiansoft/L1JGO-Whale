package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 副本系統在缺少世界、副本或日誌時要安全略過。
func TestQuestWorldGuards(t *testing.T) {
	s := &QuestWorldSystem{instances: map[int32]*world.QuestInstance{}}
	s.Update(0) // 沒有副本表
	s.OnNpcDeath(&world.NpcInfo{})
	s.silentExit(nil)
	s.silentExit(&world.PlayerInfo{ShowID: 0})
	s.endInstance(nil, "測試")
	s.cleanupDungeonNpcs(nil)
	s.cleanupDungeonNpcs(world.NewQuestInstance(1, 1, 1, 0, false, 0))
	s.broadcastSceneJob(world.NewQuestInstance(1, 1, 1, 0, false, 0), world.SceneJob{})
	s.logf("沒有 deps")
	(&QuestWorldSystem{deps: &handler.Deps{}}).logf("沒有日誌")
}

// 食人妖精賽跑：沒有跑者、查不到彩券紀錄時的回應。
func TestBugBearRaceEmptyStates(t *testing.T) {
	r := &BugBearRaceSystem{results: map[int32]raceResult{}}
	if r.StatusPage() != nil {
		t.Error("沒有跑者沒有狀態頁")
	}
	r.RecordBet(1, 1) // 不是賽跑彩券：忽略
	if _, ok := r.TicketPrice(1); ok {
		t.Error("不是賽跑彩券沒有價格")
	}
	if shop := r.Shop(nil); shop == nil || shop.NpcID != 0 {
		t.Error("沒有基底商店也要回傳賽跑商店")
	}
}
