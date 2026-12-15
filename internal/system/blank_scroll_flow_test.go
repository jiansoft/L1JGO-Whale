package system

import "testing"

// 空白魔法卷軸寫入需要 HP/MP/魔法石的魔法：不夠就不寫、什麼都不扣；夠了全部照扣。
func TestBlankScrollChargesSkillCosts(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	p.ClassType = 3
	iu := w.deps.ItemUse.(*ItemUseSystem)
	skill := w.deps.Skills.Get(36)
	if skill == nil || skill.HpConsume == 0 || skill.ItemConsumeID == 0 {
		t.Skip("技能 36 不需要 HP 與魔法石")
	}
	stone := int32(skill.ItemConsumeID)
	scroll := give(t, w.deps, p, 40094, 10)
	write := func() bool { ok := iu.UseBlankMagicScroll(p.Session, p, scroll, 35); w.drain(); return ok }
	reset := func(hp, mp int32) { p.HP, p.MP = hp, mp }

	reset(int32(skill.HpConsume), 1000)
	if write() {
		t.Fatal("HP 不夠不應寫入")
	}
	reset(1000, int32(skill.MpConsume)-1)
	if skill.MpConsume > 0 && write() {
		t.Fatal("MP 不夠不應寫入")
	}
	reset(1000, 1000)
	if write() {
		t.Fatal("沒有魔法石不應寫入")
	}
	if scroll.Count != 10 {
		t.Fatal("失敗時不應扣卷軸")
	}

	give(t, w.deps, p, stone, int32(skill.ItemConsumeCount)+1)
	if !write() {
		t.Fatal("條件齊全應寫入")
	}
	if p.HP != 1000-int32(skill.HpConsume) || p.MP != 1000-int32(skill.MpConsume) || total(p, stone) != 1 || total(p, 40859+35) != 1 {
		t.Fatalf("HP=%d MP=%d 魔法石=%d 卷軸成品=%d", p.HP, p.MP, total(p, stone), total(p, 40859+35))
	}
	if !write() || total(p, stone) != 0 {
		t.Fatal("剩最後一顆魔法石時用完應移除")
	}
	if iu.UseBlankMagicScroll(p.Session, p, nil, 0) {
		t.Fatal("沒有卷軸不應成功")
	}
	bad := give(t, w.deps, p, 40094, 1)
	bad.ItemID = 40094
	if iu.UseBlankMagicScroll(p.Session, p, bad, 99) {
		t.Fatal("超出範圍的魔法不應寫入")
	}
}
