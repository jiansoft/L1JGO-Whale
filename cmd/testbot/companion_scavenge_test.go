package main

import (
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

const treasureID = firstGroundID + 5

// dropped 讓 b 看到 at 有一樣東西。
func (b *companion) dropped(id int32, name string, at point) {
	b.spot(id, leftover{at: at, name: name, count: 1})
}

func TestScavengesWhatIsWorthTaking(t *testing.T) {
	now := time.Now()
	near := func(b *companion) point { return point{b.at.x + 5, b.at.y} }
	for name, tt := range map[string]struct {
		label string
		set   func(b *companion)
		want  bool
	}{
		"錢":        {"金幣 (500)", nil, true},
		"賣得掉的裝備":   {"+1 大馬士革 鋼爪", nil, true},
		"勇敢藥水留給騎士": {"勇敢藥水 (3)", nil, true},
		"認不出來":     {"看不懂的東西", nil, true},
		"正在打怪":     {"金幣 (500)", func(b *companion) { b.target = 700 }, false},
		"高手也要自己撿":  {"金幣 (500)", func(b *companion) { b.mentor = true }, true},
		"主人叫他待著":   {"金幣 (500)", func(b *companion) { b.mode = modeStay }, false},
		"背不動了":     {"金幣 (500)", func(b *companion) { b.load = loadNoRegen }, false},
		"先逃命":      {"金幣 (500)", func(b *companion) { b.hp = b.maxHP / 4 }, false},
		"隊友留給別人的":  {"金幣 (500)", func(b *companion) { b.crew.leaveFor("別人", place{b.mapID, near(b)}, now) }, false},
		"別人已經要去撿了": {"金幣 (500)", func(b *companion) { b.crew.keepFor(treasureID, "別人", now.Add(time.Minute)) }, false},
		"真人倒在旁邊":   {"金幣 (500)", func(b *companion) { b.actors[90] = actor{at: near(b), player: true, dead: true, name: "真人"} }, true},
		"不值錢的":     {"肉", nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			b, _ := squadOf(t)
			if tt.set != nil {
				tt.set(b)
			}
			b.dropped(treasureID, tt.label, near(b))
			if _, _, ok := b.scavenge(now); ok != tt.want {
				t.Fatalf("去撿是 %v", ok)
			}
			if !tt.want {
				return
			}
			for range 10 { // 走過去，再撿起來
				pkt, _, ok := b.scavenge(now)
				if !ok {
					break
				}
				if pkt != nil && pkt.Bytes()[0] == packet.C_OPCODE_GET {
					if b.at.distance(near(b)) > pickNear+5 || b.grabbed != treasureID {
						t.Error("還沒走到就撿")
					}
					return
				}
			}
			t.Error("沒有撿起來")
		})
	}
}

func TestLeavesDistantThings(t *testing.T) {
	b, _ := squadOf(t)
	b.dropped(treasureID, "金幣 (500)", point{b.at.x + scavengeNear + 1, b.at.y})
	if _, _, ok := b.scavenge(time.Now()); ok {
		t.Error("太遠了，不要特地跑過去")
	}
}

// 撿到比較好的就換上。
func TestWearsBetterGearFromTheGround(t *testing.T) {
	now := time.Now()
	b, _ := squadOf(t)
	b.str, b.dex = 18, 12
	b.give(t, 1, ivoryAxe, 1, " ($9)")
	id := int32(20000) // 防具從這裡開始編號：找一件比較好、商店又不收購的
	for ; id < 21000; id++ {
		if info := b.crew.book.items.Get(id); b.gain(info, 0) > 0 && b.crew.book.price[id] == 0 {
			break
		}
	}
	info := b.crew.book.items.Get(id)
	if info == nil {
		t.Fatal("前提是有比較好的防具")
	}
	b.dropped(treasureID, info.Name, b.at)
	if !b.bears(b.litter[treasureID]) {
		t.Fatalf("%s比身上的好，重一點也要撿", info.Name)
	}
	b.give(t, 2, info.ItemID, 1, "")
	if got := used(b.wear(now)); got != 2 {
		t.Errorf("撿到比較好的%s，應該換上，卻用了 %d", info.Name, got)
	}
}

// 自己用不到的，走過去放在想要的盟友腳邊，他再撿走；不是同一個血盟的不給。
func TestPassesSpareGearToClanmate(t *testing.T) {
	const wafer = 40068 // 精靈餅乾：妖精才吃得了
	for name, tt := range map[string]struct {
		clan string
		item int32
		want bool
	}{
		"他穿了比較好":    {"曙光旅團", greatShield, true},
		"他才吃得了":     {"曙光旅團", wafer, true},
		"不是同一個血盟的人": {"蒼狼聯盟", greatShield, false},
	} {
		t.Run(name, func(t *testing.T) {
			now := time.Now()
			knight, mate := squadOf(t)
			for _, b := range []*companion{knight, mate} {
				b.crew.cfg.goal, b.str, b.dex, b.clan = 45, 18, 12, "曙光旅團"
			}
			mate.clan, mate.at.x = tt.clan, knight.at.x+10
			knight.give(t, 1, bigAxe, 1, " ($9)")
			knight.give(t, 2, tt.item, 1, "")
			if tt.item == greatShield {
				mate.class, mate.bag = classKnight, nil
				mate.give(t, 3, ivoryAxe, 1, " ($9)")
			}
			for range 2 { // 第二次才看得到對方的近況
				for _, b := range []*companion{knight, mate} {
					b.nextCovet = time.Time{}
					b.report(now)
				}
			}
			for range 20 {
				pkt, _, ok := knight.passDown(now)
				if ok != tt.want {
					t.Fatalf("送過去是 %v", ok)
				}
				if !ok {
					return
				}
				if pkt == nil || pkt.Bytes()[0] != packet.C_OPCODE_DROP {
					continue
				}
				if knight.at.distance(mate.at) > almsReach {
					t.Fatal("還沒走到他旁邊就放下了")
				}
				mate.dropped(treasureID, "東西", knight.at)
				if _, _, ok := mate.collect(now); !ok {
					t.Error("留給他的，應該去撿")
				}
				return
			}
			t.Error("一直沒有送到")
		})
	}
}

// 盟友一直走，追不上就算了，過一陣子再說。
func TestStopsChasingBusyClanmate(t *testing.T) {
	now := time.Now()
	knight, mate := squadOf(t)
	for _, b := range []*companion{knight, mate} {
		b.crew.cfg.goal, b.clan = 45, "曙光旅團"
	}
	knight.give(t, 2, 40068, 1, "")
	mate.at.x = knight.at.x + 10
	mate.report(now)
	if _, _, ok := knight.passDown(now); !ok {
		t.Fatal("應該走過去")
	}
	knight.at.x = mate.at.x - 10
	if _, _, ok := knight.passDown(now.Add(kinChase + time.Second)); ok {
		t.Error("追太久了，應該放棄")
	}
	if _, _, ok := knight.passDown(now.Add(kinChase + 2*time.Second)); ok {
		t.Error("剛放棄，不要馬上又追")
	}
}

// 勇敢藥水、生命之樹果實是職業適用的才買，錢多的多帶幾瓶。
func TestBuysBravePotionsForOwnClass(t *testing.T) {
	for name, tt := range map[string]struct {
		class      int
		item, gold int32
		want       bool
	}{
		"騎士":      {classKnight, bravePotionID, 12000, true},
		"騎士的錢不夠":  {classKnight, bravePotionID, 8000, false},
		"妖精喝不了":   {classElf, bravePotionID, 50000, false},
		"龍騎士":     {classDragonKnight, lifeFruitID, 6000, true},
		"幻術師":     {classIllusionist, lifeFruitID, 6000, true},
		"騎士吃不了果實": {classKnight, lifeFruitID, 50000, false},
	} {
		t.Run(name, func(t *testing.T) {
			b := trainee(t, tt.class, 20)
			b.give(t, 1, adenaID, tt.gold, "")
			i := slices.IndexFunc(b.crew.book.merchants, func(m merchant) bool { return sells(m.shop, tt.item) })
			if i < 0 {
				t.Fatal("前提是有店在賣")
			}
			n := b.wanted(tt.item, b.crew.book.merchants[i].shop)
			if (n > 0) != tt.want || n > bravesMost {
				t.Errorf("要買 %d 瓶", n)
			}
		})
	}
}

// 地上的治癒藥水撿起來就能喝，不能當成雜物。
func TestKnowsWaterOnTheGround(t *testing.T) {
	water := fighter(t, 20, 300).crew.book.items.Get(healPotionID)
	if got := (leftover{name: water.Name, info: water, count: 3}).carried(); got.heals == 0 || got.count != 3 {
		t.Errorf("三瓶%s當成 %+v", water.Name, got)
	}
}
