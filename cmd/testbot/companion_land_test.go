package main

import "testing"

func TestLandDividesByWater(t *testing.T) {
	// 中間一直行是水，兩邊各是一塊陸地
	wet := func(p point) bool { return p.x == 5 }
	l := &land{width: 11, height: 4}
	l.divide(func(from point, h byte) bool { return !wet(from) && !wet(from.step(h)) })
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
