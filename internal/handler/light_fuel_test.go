package handler

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func TestLightItemFuelAndRefuel(t *testing.T) {
	if DefaultLightFuel(40001) != 1800 || DefaultLightFuel(40002) != 3600 || DefaultLightFuel(40005) != 600 || DefaultLightFuel(40004) != 0 || DefaultLightFuel(99999) != 0 {
		t.Fatal("DefaultLightFuel 回傳錯誤")
	}

	ws := world.NewState()
	deps := &Deps{World: ws, Log: zap.NewNop()}
	sess := newHandlerTestSession(t, 301)
	p := &world.PlayerInfo{SessionID: sess.ID, Session: sess, CharID: 1, MapID: 4, Inv: world.NewInventory()}
	ws.AddPlayer(p)

	lantern := p.Inv.AddItem(40002, 1, "燈籠", 0, 0, false, 1)
	magic := p.Inv.AddItem(40004, 1, "魔法燈籠", 0, 0, false, 1)
	oil := p.Inv.AddItem(40003, 2, "燈油", 0, 0, true, 1)
	info := &data.ItemInfo{ItemID: 40002, Name: "燈籠", Type: "light"}

	// 首次點亮初始化燃料為 3600
	toggleLightItem(sess, p, lantern, info, deps)
	if !lantern.Lit || lantern.LightFuel != 3600 {
		t.Fatalf("燈籠首次點亮應 Lit=true, Fuel=3600，got Lit=%v Fuel=%d", lantern.Lit, lantern.LightFuel)
	}

	// 模擬燃料剩 1 秒並燃盡
	lantern.LightFuel = 1
	magic.Lit = true
	TickPlayerLightFuel(p, deps)
	if lantern.Lit || lantern.LightFuel != -1 {
		t.Fatalf("燃料耗盡應自動熄滅，got Lit=%v Fuel=%d", lantern.Lit, lantern.LightFuel)
	}
	if !magic.Lit {
		t.Fatal("魔法燈籠不應消耗燃料")
	}

	// 耗盡後無法再點亮
	toggleLightItem(sess, p, lantern, info, deps)
	if lantern.Lit {
		t.Fatal("燃料耗盡的燈籠不應再點亮")
	}

	// 燈油補充第一瓶（堆疊 2→1）
	if !RefuelLantern(sess, p, oil, deps) || lantern.LightFuel != 3600 || oil.Count != 1 {
		t.Fatalf("補充燈油失敗：fuel=%d oilCount=%d", lantern.LightFuel, oil.Count)
	}

	// 補滿後可重新點亮
	toggleLightItem(sess, p, lantern, info, deps)
	if !lantern.Lit {
		t.Fatal("補滿燃料後應可重新點亮")
	}

	// 最後一瓶燈油消耗後移除道具
	if !RefuelLantern(sess, p, oil, deps) || p.Inv.FindByObjectID(oil.ObjectID) != nil {
		t.Fatal("最後一瓶燈油應從背包移除")
	}

	// nil 防呆
	if RefuelLantern(sess, nil, oil, deps) {
		t.Fatal("nil player 應回傳 false")
	}
	TickPlayerLightFuel(nil, deps)
}
