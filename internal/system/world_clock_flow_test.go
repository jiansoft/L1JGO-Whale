package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// setGameHour 把遊戲時間撥到指定小時，測試結束後撥回原本的時間。
func setGameHour(t *testing.T, hour int) {
	t.Helper()
	start := world.GameTimeNow().Hour()
	world.SetGameTimeOffset(hour)
	t.Cleanup(func() { world.SetGameTimeOffset(start) })
}

// 天氣照設定的間隔變換並通知所有人；路燈天黑時出現、天亮時移除。
func TestWeatherAndStreetLights(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	ws := w.deps.World

	ws.Weather = 99
	weather := NewWeatherSystem(ws, config.WorldConfig{WeatherEnabled: true, WeatherInterval: 3})
	if weather.Phase(); ws.Weather == 99 {
		t.Fatal("開機時就要決定天氣")
	}
	drainSkillTestPackets(p.Session)
	for i, want := range []bool{false, false, true, false, false, true} {
		weather.Update(time.Second)
		if got := hasOpcodePacket(drainSkillTestPackets(p.Session), packet.S_OPCODE_WEATHER); got != want {
			t.Errorf("第 %d 個 tick 通知天氣=%v", i+1, got)
		}
	}
	setGameHour(t, 11)

	lights := NewLightSpawnSystem(ws, []data.LightSpawnEntry{{NpcID: 45005, X: 33000, Y: 33000, MapID: 4}, {NpcID: 99999999}}, w.deps.Npcs, w.deps.Log)
	lights.Phase()
	count := func() int {
		n := 0
		for _, npc := range ws.NpcList() {
			if npc.X == 33000 && npc.Y == 33000 {
				n++
			}
		}
		return n
	}
	world.SetGameTimeOffset(20)
	lights.Update(time.Second)
	lights.Update(time.Second)
	if count() != 1 {
		t.Fatalf("天黑應點亮路燈：%d", count())
	}
	world.SetGameTimeOffset(10)
	lights.Update(time.Second)
	if count() != 0 {
		t.Fatalf("天亮應移除路燈：%d", count())
	}
	world.SetGameTimeOffset(20)
	lights.Update(time.Second)
	if count() != 1 {
		t.Fatal("再次天黑應重新點亮")
	}
	day := NewLightSpawnSystem(ws, nil, w.deps.Npcs, w.deps.Log)
	world.SetGameTimeOffset(10)
	day.Update(time.Second)
}

// 會自動更新的對話：到時間就重送，渲染不出來或過期就停止。
func TestLiveDialogRefresh(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	ld := NewLiveDialogSystem(w.deps.World)
	ld.Phase()
	handler.RegisterLiveDialogRenderer("test_live", func(*world.PlayerInfo) string { return "body" })
	now := time.Now().Unix()

	p.LiveDialog = &world.LiveDialogState{NpcObjID: 5, RenderKey: "test_live", ExpiresAt: now + 60, NextRefreshAt: now, IntervalSec: 1}
	drainSkillTestPackets(p.Session)
	ld.Update(time.Second)
	if len(drainSkillTestPackets(p.Session)) == 0 || p.LiveDialog.NextRefreshAt != now+1 {
		t.Fatal("到時間應重送對話")
	}
	ld.Update(time.Second) // 還沒到下次刷新
	if len(drainSkillTestPackets(p.Session)) != 0 {
		t.Fatal("未到刷新時間不應重送")
	}
	p.LiveDialog.RenderKey = "不存在"
	p.LiveDialog.NextRefreshAt = 0
	ld.Update(time.Second)
	if p.LiveDialog != nil {
		t.Fatal("渲染不出內容應停止")
	}
	p.LiveDialog = &world.LiveDialogState{RenderKey: "test_live", ExpiresAt: now - 1}
	ld.Update(time.Second)
	if p.LiveDialog != nil {
		t.Fatal("過期應停止")
	}
	ld.Update(time.Second) // 沒有開著對話的人不動作
	NewLiveDialogSystem(nil).Update(time.Second)
}

// 魔法商店扣錢學魔法；buff 加成套上再拿掉要回到原值。
func TestSpellShopAndBuffStatRoundTrip(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	shop := NewSpellShopSystem(w.deps)
	spells := []*data.SkillInfo{w.deps.Skills.Get(1), w.deps.Skills.Get(2)}
	shop.BuySpells(p.Session, p, spells, 100) // 沒錢
	if len(p.KnownSpells) != 0 {
		t.Fatal("沒有金幣不應學到魔法")
	}
	give(t, w.deps, p, world.AdenaItemID, 300)
	shop.BuySpells(p.Session, p, spells, 100)
	if total(p, world.AdenaItemID) != 200 || len(p.KnownSpells) != 2 {
		t.Fatalf("金幣=%d 魔法=%v", total(p, world.AdenaItemID), p.KnownSpells)
	}
	shop.BuySpells(p.Session, p, nil, 200)
	if p.Inv.FindByItemID(world.AdenaItemID) != nil {
		t.Fatal("金幣用完應從背包移除")
	}

	before, str, crit := statsOf(p), p.Str, p.MagicCritical
	buff := &world.ActiveBuff{SkillID: 42, DeltaAC: -3, DeltaStr: 1, DeltaDex: 2, DeltaCon: 3, DeltaWis: 4, DeltaIntel: 5, DeltaCha: 6,
		DeltaMaxHP: 7, DeltaMaxMP: 8, DeltaHitMod: 9, DeltaDmgMod: 10, DeltaSP: 11, DeltaMR: 12, DeltaHPR: 13, DeltaMPR: 14,
		DeltaBowHit: 15, DeltaBowDmg: 16, DeltaWeightPct: 17, DeltaDodge: 18, DeltaFireRes: 19, DeltaWaterRes: 20,
		DeltaWindRes: 21, DeltaEarthRes: 22, DeltaRegistSustain: 23, DeltaRegistFreeze: 24, DeltaRegistStun: 25,
		DeltaRegistStone: 26, DeltaRegistBlind: 27, DeltaRegistSleep: 28, DeltaMagicCritical: 29}
	w.skill.ApplyBuffStats(p, buff)
	if p.Str != str+1 || p.MagicCritical == crit {
		t.Fatal("buff 加成沒有套上")
	}
	w.skill.revertBuffStats(p, buff)
	if statsOf(p) != before {
		t.Fatalf("拿掉 buff 後沒有回到原值：%+v → %+v", before, statsOf(p))
	}
}
