package main

import (
	"testing"
	"time"
)

// 在大洞穴倒下重生後，沒有水就先在村裡養血，養好再出去；村外、有水、被打時都不等。
func TestRecuperatesInCavernVillage(t *testing.T) {
	now := time.Now()
	home := func() *companion {
		b := growingCompanion(t, classKnight, 54)
		b.onTerrain(t)
		b.mode, b.mapID, b.at, b.con, b.hp, b.maxHP = modeFree, cavernMap, point{32599, 32916}, 18, 54, 1060
		return b
	}
	b := home()
	from := b.at
	b.entered = true
	if b.decide(now); b.healBy.IsZero() || !b.recuperate(now) || b.at != from {
		t.Fatal("只有 54 點血、沒有水，應該先待在村裡")
	}
	if b.recuperate(now.Add(healPatient + time.Second)) {
		t.Error("養太久了還是要走")
	}
	b = home()
	if b.hp = b.maxHP * healedPart / 10; b.recuperate(now) {
		t.Error("血夠了就出發")
	}
	b = home()
	if b.give(t, 9, healPotionID, 40, " (40)"); b.recuperate(now) {
		t.Error("有水就用喝的")
	}
	b = home()
	if b.at = (point{32700, 32700}); b.recuperate(now) {
		t.Error("村外不安全，不能站著養血")
	}
	b = home()
	if b.mapID, b.at = rally.mapID, rally.at; b.recuperate(now) {
		t.Error("大陸的村莊買得到水，不用養")
	}
}

// 去大洞穴的人多帶水，剩 30 瓶就回去買；在別的地方照舊。
func TestCarriesMoreWaterToCavern(t *testing.T) {
	b := growingCompanion(t, classKnight, 54)
	b.give(t, 8, adenaID, 200000, "")
	b.veteran, b.mode, b.mapID, b.camp = true, modeFree, rally.mapID, 0
	if b.thirstyBelow() != stockLow || b.stockUpTo() != stockFull {
		t.Errorf("在大陸練功：%d／%d", b.thirstyBelow(), b.stockUpTo())
	}
	b.mapID = cavernMap
	if b.thirstyBelow() != cavernLow || b.stockUpTo() != cavernFull {
		t.Errorf("在大洞穴：%d／%d", b.thirstyBelow(), b.stockUpTo())
	}
}
