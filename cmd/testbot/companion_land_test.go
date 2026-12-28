package main

import "testing"

func TestLandDividesByWater(t *testing.T) {
	// 中間一直行是水，兩邊各是一塊陸地
	wet := func(p point) bool { return p.x == 5 }
	l := &land{width: 11, height: 4}
	l.survey(func(from point, h byte) bool { return !wet(from) && !wet(from.step(h)) })
	if l.at(point{1, 1}) != l.at(point{4, 3}) {
		t.Error("同一邊應該走得到")
	}
	if l.at(point{1, 1}) == l.at(point{8, 1}) {
		t.Error("隔著水，不該當成走得到")
	}
	if l.at(point{99, 1}) != 0 {
		t.Error("地圖外面不是陸地")
	}
}

func TestSkipsGroundsAcrossWater(t *testing.T) {
	b := fighter(t, 25, 350)
	b.onTerrain(t)
	village := point{33084, 33391}
	if !b.crew.lands.joined(b.crew.maps, 4, village, point{33050, 33440}) {
		t.Error("銀騎士村外走得到")
	}
	if b.crew.lands.joined(b.crew.maps, 4, village, point{33535, 33174}) && b.crew.lands.joined(b.crew.maps, 4, village, point{33515, 33195}) {
		t.Error("海音的這兩個點隔著水，不會兩邊都走得到")
	}
}

// 走得過去卻走不回來的縫不算路，不然走進去就出不來了。
func TestLandIgnoresOneWayGaps(t *testing.T) {
	east := func(p point) bool { return p.x >= 5 } // 直行 4 和 5 之間是牆，(5,1) 和 (4,2) 之間有一條縫
	wall := point{8, 2}                            // 誰都走不進去，但是走得出來
	gap, inside := point{5, 1}, point{4, 2}
	for _, c := range []struct {
		why   string
		back  bool
		opens bool
	}{{"只能往裡走", false, false}, {"來回都走得通", true, true}} {
		l := &land{width: 11, height: 4}
		l.survey(func(from point, h byte) bool {
			to := from.step(h)
			return to != wall && (east(from) == east(to) || from == gap && to == inside || c.back && from == inside && to == gap)
		})
		if l.open(gap, 5) != c.opens || (l.at(gap) == l.at(inside)) != c.opens {
			t.Errorf("%s：走得過去 %v，第 %d 塊和第 %d 塊", c.why, l.open(gap, 5), l.at(gap), l.at(inside))
		}
		if l.at(wall) != 0 || !l.open(wall, 0) || l.open(point{8, 1}, 4) {
			t.Errorf("%s：牆裡（第 %d 塊）走得出來、走不進去", c.why, l.at(wall))
		}
	}
	var none *land
	if none.open(gap, 5) || none.at(gap) != 0 {
		t.Error("沒有地圖資料時哪裡都不能走")
	}
}

// 傳送師站在櫃台後面時，隔著幾格也能說話；用踩的洞口要走到旁邊。
func TestLandReachesOverTheCounter(t *testing.T) {
	l := &land{width: 12, height: 5}
	l.survey(func(from point, h byte) bool {
		to := from.step(h)
		return from.x != 6 && to.x != 6 && (from.x < 6) == (to.x < 6) // 直行 6 是櫃台
	})
	customer, keeper := l.shores(point{2, 2}), point{8, 2}
	for reach, want := range map[int32]bool{0: false, 1: false, dealRange: true} {
		if got := l.joins(customer, keeper, reach); got != want {
			t.Errorf("離 %d 格就可以時，走得到 %v", reach, got)
		}
	}
	if len(l.shores(point{6, 2})) != 2 {
		t.Errorf("站在中間時，兩邊都算：%v", l.shores(point{6, 2}))
	}
	if !l.joins(nil, keeper, 0) {
		t.Error("不知道自己在哪一塊時，當成走得到")
	}
}
