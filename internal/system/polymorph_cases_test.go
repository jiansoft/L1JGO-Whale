package system

// 變身：條件不符時不變也不扣卷軸；取消變身與疊著用的卷軸只扣一張。

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

func TestPolymorphRefusals(t *testing.T) {
	w := newFullWorld(t)
	s := w.deps.Polymorph.(*PolymorphSystem)
	p := w.player(t, 1, "甲")
	p.Level = 80
	var npcOnly, normal *data.PolymorphInfo
	for id := range int32(20000) {
		if info := w.deps.Polys.GetByID(id); info != nil {
			if info.MinLevel <= 80 && !info.IsMatchCause(data.PolyCauseMagic) {
				npcOnly = info
			} else if normal == nil && info.IsMatchCause(data.PolyCauseMagic) && info.IsMatchCause(data.PolyCauseNPC) && info.MinLevel <= 1 {
				normal = info
			}
		}
	}
	if npcOnly == nil || normal == nil {
		t.Fatal("變身表缺少測試用的外型")
	}
	scroll := give(t, w.deps, p, 40088, 5)
	check := func(name string, use func()) {
		t.Helper()
		w.drain()
		use()
		if p.TempCharGfx != 0 || scroll.Count != 5 {
			t.Errorf("%s：不應變身或扣卷軸 gfx=%d 剩 %d", name, p.TempCharGfx, scroll.Count)
		}
	}
	check("外型不存在", func() { s.DoPoly(p, 99999999, 60, data.PolyCauseMagic) })
	check("不是用魔法變的", func() { s.DoPoly(p, npcOnly.PolyID, 60, data.PolyCauseMagic) })
	check("卷軸變不了的外型", func() { s.UsePolyScroll(p.Session, p, scroll, npcOnly.Name) })
	check("技能變不了的外型", func() {
		p.PendingPolySkill = true
		s.UsePolySkill(p.Session, p, npcOnly.Name)
	})
	check("沒有上榜的英雄外型", func() { s.DoPoly(p, 13715, 60, data.PolyCauseNPC) })
	check("沒有外型資料", func() { s.applyPoly(p, nil, 60) })

	polys := w.deps.Polys
	w.deps.Polys = nil
	check("沒有變身表", func() {
		s.DoPoly(p, normal.PolyID, 60, data.PolyCauseMagic)
		s.UsePolyScroll(p.Session, p, scroll, normal.Name)
		p.PendingPolySkill = true
		s.UsePolySkill(p.Session, p, normal.Name)
	})
	w.deps.Polys = polys

	direct := give(t, w.deps, p, handler.ItemSharnaPolyLevel30, 2)
	check("禁止變身的地圖", func() {
		p.MapID = 5300
		s.UseDirectPolyScroll(p.Session, p, direct)
		p.MapID = sweepMap
	})
	check("等級不夠", func() {
		p.Level = 29
		s.UseDirectPolyScroll(p.Session, p, direct)
		p.Level = 80
	})
	check("不明的職業", func() {
		p.ClassType = 99
		s.UseDirectPolyScroll(p.Session, p, direct)
		p.ClassType = 0
	})
	if direct.Count != 2 {
		t.Errorf("夏納卷軸不應扣 %d", direct.Count)
	}

	// 變身兩次只留後面那一次的效果；空白名字取消變身
	s.UsePolyScroll(p.Session, p, scroll, normal.Name)
	s.DoPoly(p, normal.PolyID, 60, data.PolyCauseMagic)
	if p.TempCharGfx != normal.PolyID || scroll.Count != 4 {
		t.Fatalf("應該變身並扣一張 %d %d", p.TempCharGfx, scroll.Count)
	}
	w.drain()
	s.UsePolyScroll(p.Session, p, scroll, "")
	if p.TempCharGfx != 0 || scroll.Count != 3 {
		t.Errorf("取消變身扣一張 %d %d", p.TempCharGfx, scroll.Count)
	}
	scroll.Count = 1
	p.TempCharGfx = normal.PolyID
	w.drain()
	s.UsePolyScroll(p.Session, p, scroll, "")
	if p.Inv.FindByObjectID(scroll.ObjectID) != nil {
		t.Error("最後一張用掉後要從背包消失")
	}
	// 身上殘留的變形術效果會被新的取代
	p.AddBuff(&world.ActiveBuff{SkillID: handler.SkillShapeChange, TicksLeft: 5, DeltaStr: 3})
	p.Str += 3
	before := p.Str
	s.DoPoly(p, normal.PolyID, 60, data.PolyCauseMagic)
	if p.Str != before-3 {
		t.Errorf("舊效果要退掉 %d→%d", before, p.Str)
	}
}
