package main

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// 弓箭手打怕銀的怪物換成銀箭，打別的換回普通的，把銀箭留著。
func TestArcherPicksArrows(t *testing.T) {
	const (
		skeletonID        = 45269 // 骷髏警衛
		blackMithrilArrow = 40747 // 傷害 11 點，但是不死系不怕
	)
	b := growingCompanion(t, classElf, 30)
	b.hp, b.maxHP = 400, 400
	b.give(t, 1, 172, 1, " ($9)")
	b.give(t, 2, arrowID, 300, " (300)")
	now := time.Now()
	shoot := func(npcID int32) (chosen int32) { // 射一箭；要先換箭時回傳換成哪一種
		t.Helper()
		b.wild(t, mobID, npcID, point{b.at.x + 1, b.at.y})
		b.engage(mobID, false)
		for range 2 {
			b.nextAttack, b.nextSpell = time.Time{}, now.Add(time.Hour)
			pkt, _, ok := b.fight(now)
			if !ok || pkt == nil {
				t.Fatal("應該射箭")
			}
			r := packet.NewReader(pkt.RawBytes())
			switch pkt.RawBytes()[0] {
			case packet.C_OPCODE_FAR_ATTACK:
				return chosen
			case packet.C_OPCODE_USE_ITEM:
				chosen = r.ReadD()
			}
		}
		t.Fatal("換好箭就要射出去")
		return 0
	}
	if got := shoot(skeletonID); got != 0 {
		t.Error("只有一種箭，伺服器自己會用，不必選")
	}
	b.give(t, 3, silverArrowID, 50, " (50)")
	for i, tt := range []struct{ npc, want int32 }{{skeletonID, 3}, {skeletonID, 0}, {goblinID, 2}, {goblinID, 0}, {skeletonID, 3}} {
		if got := shoot(tt.npc); got != tt.want {
			t.Errorf("第 %d 箭打 %d，換成 %d，應該是 %d", i+1, tt.npc, got, tt.want)
		}
	}
	b.lose(2)
	if got := shoot(goblinID); got != 0 {
		t.Error("只剩一種箭，不用換")
	}
	b.give(t, 2, arrowID, 300, " (300)") // 新買的排在銀箭後面
	if got := shoot(goblinID); got != 2 {
		t.Errorf("銀箭要留著，卻是 %d", got)
	}
	b.give(t, 4, blackMithrilArrow, 20, " (20)")
	if got := shoot(goblinID); got != 4 {
		t.Errorf("有更強的箭就用，卻是 %d", got)
	}
	if got := shoot(skeletonID); got != 3 {
		t.Errorf("打不死系，銀箭比更強的箭有效，卻是 %d", got)
	}
}

// 估計傷害時要算對箭與武器的材質，不然弓箭手有銀箭也以為打不贏不死系。
func TestStrikeCountsSilver(t *testing.T) {
	book, err := testBook()
	if err != nil {
		t.Fatal(err)
	}
	skeleton, goblin := foeOf(book, 45269), foeOf(book, goblinID)
	archer := growingCompanion(t, classElf, 30)
	archer.give(t, 1, 172, 1, " ($9)")
	if _, s := archer.strike(skeleton); s.AmmoDice != 6 {
		t.Errorf("沒有箭時先照普通的算，卻是 %d", s.AmmoDice)
	}
	archer.give(t, 2, arrowID, 300, " (300)")
	plain, before := archer.strike(skeleton)
	archer.give(t, 3, silverArrowID, 50, " (50)")
	silver, after := archer.strike(skeleton)
	if plain == silver {
		t.Error("換了箭，不能沿用以前算的傷害")
	}
	if before.AmmoDice != 6 || after.AmmoDice != 7 || after.WeaponBonus-before.WeaponBonus != 10 {
		t.Errorf("銀箭的傷害骰 %d→%d，加成多 %d", before.AmmoDice, after.AmmoDice, after.WeaponBonus-before.WeaponBonus)
	}
	if _, s := archer.strike(goblin); s.AmmoDice != 6 || s.WeaponBonus != before.WeaponBonus {
		t.Errorf("打不怕銀的射普通的箭，卻是 %d 與 %d", s.AmmoDice, s.WeaponBonus)
	}
	big := *goblin
	big.Size = "large"
	if _, s := archer.strike(&big); s.AmmoDice != 5 {
		t.Errorf("打大型的怪物，普通的箭是 5 點，卻是 %d", s.AmmoDice)
	}
	knight := growingCompanion(t, classKnight, 30)
	knight.give(t, 1, 29, 1, " ($9)") // 銀長劍
	_, onSkeleton := knight.strike(skeleton)
	_, onGoblin := knight.strike(goblin)
	if onSkeleton.WeaponBonus-onGoblin.WeaponBonus != 10 {
		t.Errorf("銀長劍打不死系要多算 10 點，卻是 %d", onSkeleton.WeaponBonus-onGoblin.WeaponBonus)
	}
}

func TestFearsSilver(t *testing.T) {
	for kind, want := range map[int16]bool{data.UndeadNone: false, data.UndeadNormal: true, data.UndeadDemon: false, data.UndeadBoss: true, data.UndeadNoWeakness: false, data.UndeadSilverOnly: true} {
		if fearsSilver(&data.NpcTemplate{UndeadType: kind}) != want {
			t.Errorf("第 %d 種怕不怕銀應該是 %v", kind, want)
		}
	}
	if fearsSilver(nil) {
		t.Error("認不出來的怪物，不要浪費銀箭")
	}
	for material, want := range map[string]bool{"silver": true, "mithril": true, "oriharukon": true, "steel": false} {
		if silvery(&data.ItemInfo{Material: material}) != want {
			t.Errorf("%s 算不算銀製的應該是 %v", material, want)
		}
	}
}

// 拿弓的人順路補銀箭；沒有弓、沒什麼錢或還有很多就不買。
func TestArcherBuysSilverArrows(t *testing.T) {
	shop := &data.Shop{SellingItems: []*data.ShopItem{{ItemID: silverArrowID, SellingPrice: 1, PackCount: 5}}}
	for _, tt := range []struct {
		name         string
		bow          bool
		silver, gold int32
		want         int32
	}{
		{"快用完了", true, 99, 2000, 401},
		{"還夠", true, 100, 2000, 0},
		{"沒什麼錢", true, 0, 1999, 0},
		{"沒有弓", false, 0, 2000, 0},
	} {
		b := growingCompanion(t, classElf, 30)
		if tt.bow {
			b.give(t, 1, 172, 1, " ($9)")
		}
		b.holdsOnly(t, 2, adenaID, tt.gold)
		if tt.silver > 0 {
			b.holdsOnly(t, 3, silverArrowID, tt.silver)
		}
		if got := b.wanted(silverArrowID, shop); got != tt.want {
			t.Errorf("%s：想買 %d 支，應該是 %d", tt.name, got, tt.want)
		}
	}
}
