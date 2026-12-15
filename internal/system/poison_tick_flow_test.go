package system

import "testing"

// 中毒與詛咒麻痺的計時：傷害毒定時扣血會毒死人，麻痺毒先延遲再麻痺，詛咒麻痺同樣兩段。
func TestPoisonAndCurseTimers(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	tick := func(n int) {
		for range n {
			TickPlayerPoison(p, w.deps)
			TickPlayerCurse(p, w.deps)
		}
		w.drain()
	}

	p.HP = 500
	p.PoisonType, p.PoisonTicksLeft, p.PoisonDmgAmount = 1, 100, 0
	tick(15)
	if p.HP != 480 {
		t.Fatalf("傷害毒每 3 秒扣 20：HP=%d", p.HP)
	}
	tick(100)
	if p.PoisonType != 0 || p.HP != 380 {
		t.Fatalf("毒應到期解除：類型=%d HP=%d", p.PoisonType, p.HP)
	}
	p.HP = 10
	p.PoisonType, p.PoisonTicksLeft, p.PoisonDmgIntervalTicks, p.PoisonDmgAmount = 1, 100, 5, 30
	tick(5)
	if !p.Dead || p.PoisonType != 0 {
		t.Fatalf("毒應能毒死人：死亡=%v 類型=%d", p.Dead, p.PoisonType)
	}
	p.Dead, p.HP = false, 500
	tick(1) // 死人不計時

	// 沉默毒沒有時限，解毒後解除沉默
	p.PoisonType, p.Silenced = 2, true
	tick(500)
	if p.PoisonType != 2 || !p.Silenced {
		t.Fatal("沉默毒不應自行解除")
	}
	CurePoison(p, w.deps)
	if p.Silenced || p.PoisonType != 0 {
		t.Fatal("解毒後應解除沉默")
	}

	// 麻痺毒：延遲期間可動，之後麻痺，最後解除
	p.PoisonType, p.PoisonTicksLeft, p.PoisonParalysisTicks = 3, 10, 0
	tick(9)
	if p.Paralyzed {
		t.Fatal("延遲期間不應麻痺")
	}
	tick(1)
	if !p.Paralyzed || p.PoisonType != 4 || p.PoisonTicksLeft != 80 {
		t.Fatalf("延遲後應麻痺：類型=%d 剩餘=%d", p.PoisonType, p.PoisonTicksLeft)
	}
	tick(80)
	if p.Paralyzed || p.PoisonType != 0 {
		t.Fatal("麻痺毒到期應解除麻痺")
	}

	// 詛咒麻痺：延遲 → 麻痺 4 秒 → 解除；麻痺中可用解除詛咒治好
	p.CurseType, p.CurseTicksLeft = 1, 5
	tick(5)
	if !p.Paralyzed || p.CurseType != 2 {
		t.Fatal("詛咒延遲後應麻痺")
	}
	tick(20)
	if p.Paralyzed || p.CurseType != 0 {
		t.Fatal("詛咒麻痺到期應解除")
	}
	p.CurseType, p.CurseTicksLeft = 1, 1
	tick(1)
	CureCurseParalysis(p, w.deps)
	CureCurseParalysis(p, w.deps)
	if p.Paralyzed || p.CurseType != 0 {
		t.Fatal("治療後應解除詛咒麻痺")
	}
}
