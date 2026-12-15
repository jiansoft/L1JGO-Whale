package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
)

// 變形卷軸：等級不足或名稱錯誤不消耗；成功變身耗一張；空名稱解除變身也耗一張。
func TestPolyScrollRules(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	ps := w.deps.Polymorph
	scroll := give(t, w.deps, p, handler.ItemPolyScroll, 5)
	left := func() int32 { return total(p, handler.ItemPolyScroll) }

	ps.UsePolyScroll(p.Session, p, scroll, "")
	if left() != 5 {
		t.Fatal("沒有變身時解除不應消耗")
	}
	ps.UsePolyScroll(p.Session, p, scroll, "不存在的怪物")
	p.Level = 10
	ps.UsePolyScroll(p.Session, p, scroll, "dark elf polymorph")
	if left() != 5 || p.TempCharGfx != 0 {
		t.Fatalf("失敗時不應消耗或變身：剩 %d 外型 %d", left(), p.TempCharGfx)
	}
	p.Level = 60
	ps.UsePolyScroll(p.Session, p, scroll, "dark elf polymorph")
	if left() != 4 || p.TempCharGfx == 0 {
		t.Fatalf("應變身並消耗一張：剩 %d 外型 %d", left(), p.TempCharGfx)
	}
	ps.UsePolyScroll(p.Session, p, scroll, "")
	if left() != 3 || p.TempCharGfx != 0 {
		t.Fatalf("解除變身應消耗一張：剩 %d 外型 %d", left(), p.TempCharGfx)
	}

	// 最後一張用完後從背包移除
	last := give(t, w.deps, p, handler.ItemBlessedPolyScroll, 1)
	ps.UsePolyScroll(p.Session, p, last, "dark elf polymorph")
	if p.Inv.FindByObjectID(last.ObjectID) != nil {
		t.Fatal("最後一張應從背包移除")
	}
	w.drain()
}
