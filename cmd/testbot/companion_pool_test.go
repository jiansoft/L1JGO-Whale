package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

const (
	boneID    = 40407 // 骨頭碎片
	diamondID = 40044
	rubyID    = 40045
	sapphire  = 40046
	fineRuby  = 40049 // 品質紅寶石
	karifID   = 49007 // 卡立普的袋子
	clawID    = 40590 // 楊果里恩之爪，騎士 30 級的任務
	lifeID    = 40564 // 生命的卷軸，王族的任務
	keeperObj = 900
)

// porter 是威頓的倉庫管理員旁邊的盟員，身上有錢和水，該去放材料了。
func porter(t *testing.T, class int, level byte) (b *companion, now time.Time) {
	t.Helper()
	b, now = trainee(t, class, level), time.Now()
	b.onTerrain(t)
	b.at, b.load, b.str, b.con = point{33722, 32491}, 0, 18, 18
	b.clan, b.standing, b.nextStash = wolfName, world.ClanRankProbation, now
	b.nextGift, b.nextBag, b.nextShop, b.food = now.Add(time.Hour), now.Add(time.Hour), now.Add(time.Hour), 225 // 沒有別的事要辦
	b.give(t, 950, adenaID, 3000, " (3000)")
	b.give(t, 951, healPotionID, 20, " (20)")
	s, ok := b.standNear(vaultKeeper, now)
	if !ok {
		t.Fatal("威頓沒有倉庫管理員")
	}
	b.actors[keeperObj] = actor{at: s.at, name: s.nameID}
	return b, now
}

// shelves 讓 b 打開血盟倉庫，看到裡面的 goods（物件編號是道具編號加十萬），回傳接下來說要放或領哪些。
func (b *companion) shelves(t *testing.T, pkt *packet.Writer, goods ...lot) (kind byte, list []lot) {
	t.Helper()
	if pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_HACTION {
		t.Fatalf("應該請倉庫管理員打開血盟倉庫：%v", pkt)
	}
	if r := packet.NewReader(pkt.RawBytes()); r.ReadD() != keeperObj || r.ReadS() != "retrieve-pledge" {
		t.Fatal("說錯話了")
	}
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_RETRIEVE_LIST)
	w.WriteD(keeperObj)
	w.WriteH(uint16(len(goods)))
	w.WriteC(vaultList)
	for _, g := range goods {
		info := b.crew.book.items.Get(g.item)
		w.WriteD(100_000 + g.item)
		w.WriteC(0)
		w.WriteH(uint16(info.InvGfx))
		w.WriteC(byte(info.Bless))
		w.WriteD(g.count)
		w.WriteC(1)
		w.WriteS(fmt.Sprintf("%s (%d)", info.Name, g.count))
	}
	w.WriteD(vaultFee)
	b.observe(w.Bytes())
	r := b.queued(t)
	if r.ReadD() != keeperObj {
		t.Fatal("要向同一個倉庫管理員說")
	}
	kind = r.ReadC()
	for range r.ReadH() {
		list = append(list, lot{r.ReadD(), r.ReadD()})
	}
	return kind, list
}

// 回到有倉庫的村莊時，把身上的材料放進血盟倉庫，多的先放；大家從此知道裡面有什麼。
func TestStoresMaterials(t *testing.T) {
	b, now := porter(t, classKnight, 20)
	f := &b.crew.fund
	b.give(t, 960, boneID, 5, " (5)")
	b.give(t, 961, diamondID, 2, " (2)")
	if _, _, ok := b.stash(now); ok {
		t.Fatal("只有七個，先不要去放")
	}
	b.give(t, 962, rubyID, 3, " (3)")
	pkt, _, _ := b.errands(now)
	kind, list := b.shelves(t, pkt, lot{diamondID, 10}, lot{adenaID, 500})
	if want := []lot{{960, 5}, {962, 3}, {961, 2}}; kind != vaultPut || !slices.Equal(list, want) {
		t.Fatalf("要放 %v，卻是 %d：%v", want, kind, list)
	}
	if _, _, ok := b.stash(now); !ok || b.parcel == nil {
		t.Fatal("等倉庫收下")
	}
	for id := range int32(3) {
		b.lose(960 + id)
	}
	if _, _, ok := b.stash(now); ok || b.parcel != nil || !b.openedAt.IsZero() || b.ordered {
		t.Fatal("放好了")
	}
	if want := (map[int32]int32{diamondID: 12, boneID: 5, rubyID: 3}); !maps.Equal(f.shelf(wolfName), want) || f.pot(wolfName) != 500 {
		t.Errorf("倉庫裡應該有 %v，卻是 %v 和 %d 元", want, f.shelf(wolfName), f.pot(wolfName))
	}
	if f.Stored != 10 || !strings.Contains(f.report(), "放進 10 個材料") {
		t.Errorf("記的是 %d：%s", f.Stored, f.report())
	}
	if gap := b.nextStash.Sub(now); gap < stashEvery {
		t.Errorf("%v 後又去放", gap)
	}
	if !f.hold(wolfName, "別人", now) {
		t.Error("放好了要讓別人用")
	}
}

// 一次最多放十種，剩下的晚一點再來；倉庫快滿時只放裡面已經有的。
func TestStoresALittleAtATime(t *testing.T) {
	b, now := porter(t, classKnight, 20)
	kinds := slices.Sorted(maps.Keys(b.crew.book.stuff))[:12]
	for i, id := range kinds {
		b.give(t, 960+int32(i), id, 10+int32(i), " (2)")
	}
	pkt, _, _ := b.stash(now)
	_, list := b.shelves(t, pkt)
	if len(list) != stashKinds || list[0] != (lot{971, 21}) {
		t.Fatalf("放了 %d 種，先放 %v", len(list), list[0])
	}
	for _, l := range list {
		b.lose(l.item)
	}
	b.stash(now)
	if gap := b.nextStash.Sub(now); gap < stashAgain || gap > stashEvery/2 {
		t.Errorf("還有兩種沒放，%v 後再來", gap)
	}

	b, now = porter(t, classKnight, 20)
	b.give(t, 960, boneID, 20, " (20)")
	b.give(t, 961, diamondID, 9, " (9)")
	pkt, _, _ = b.stash(now)
	full := slices.Repeat([]lot{{41, 1}}, poolKinds-2)
	if _, list = b.shelves(t, pkt, append(full, lot{diamondID, 1})...); !slices.Equal(list, []lot{{960, 20}, {961, 9}}) {
		t.Fatalf("還放得下一種，卻是 %v", list)
	}
	b, now = porter(t, classKnight, 20)
	b.give(t, 960, boneID, 20, " (20)")
	b.give(t, 961, diamondID, 9, " (9)")
	pkt, _, _ = b.stash(now)
	if _, list = b.shelves(t, pkt, append(full, lot{40010, 1}, lot{diamondID, 1})...); !slices.Equal(list, []lot{{961, 9}}) {
		t.Fatalf("快滿了，只放已經有的鑽石，卻是 %v", list)
	}

	b, now = porter(t, classKnight, 20)
	b.give(t, 960, boneID, 20, " (20)")
	pkt, _, _ = b.stash(now)
	if kind, list := b.shelves(t, pkt, append(full, lot{40010, 1}, lot{diamondID, 1})...); kind != vaultTake || len(list) != 0 || b.ordered {
		t.Fatalf("沒有能放的，要按取消，卻是 %d：%v", kind, list)
	}
	later := now.Add(choreWait)
	if _, _, ok := b.stash(later); ok || b.parcel != nil || !b.nextStash.Equal(b.nextStash.Truncate(0)) || b.nextStash.Sub(later) < stashAgain {
		t.Errorf("沒放成，晚一點再來：%v", b.nextStash.Sub(later))
	}
}

// 剛上線時錯開，不要大家同時去放。
func TestStoresAtDifferentTimes(t *testing.T) {
	b, now := porter(t, classKnight, 20)
	b.give(t, 960, boneID, 20, " (20)")
	soon := 0
	for range 200 {
		b.nextStash, b.parcel = time.Time{}, nil
		b.stash(now)
		gap := b.nextStash.Sub(now)
		if gap < 0 || gap > stashEvery {
			t.Fatalf("%v 後才去放", gap)
		}
		if gap < stashEvery/2 {
			soon++
		}
	}
	if soon < 50 || soon > 150 {
		t.Errorf("兩百次裡有 %d 次在前半個小時", soon)
	}
}

// 只有大家用得到、自己用不到的才放；不能用倉庫、正在忙別的、不在倉庫旁邊時也不放。
func TestStoresOnlySpareMaterials(t *testing.T) {
	for name, bad := range map[string]func(t *testing.T, b *companion){
		"最低階級":    func(_ *testing.T, b *companion) { b.standing = world.ClanRankPublic },
		"沒有血盟":    func(_ *testing.T, b *companion) { b.clan = "" },
		"還沒到時候":   func(_ *testing.T, b *companion) { b.nextStash = b.nextStash.Add(time.Minute) },
		"剛被倉庫拒絕":  func(_ *testing.T, b *companion) { b.nextVault = b.nextStash.Add(time.Minute) },
		"跟著主人":    func(_ *testing.T, b *companion) { b.mode = modeFollow },
		"先存稅金":    func(_ *testing.T, b *companion) { b.levy = 100 },
		"先領錢":     func(_ *testing.T, b *companion) { b.draw = 100 },
		"正在攻城":    func(_ *testing.T, b *companion) { b.crew.war.raging.Store(true) },
		"離倉庫很遠":   func(_ *testing.T, b *companion) { b.at.y += 2 * townNear },
		"正要拿去換東西": func(_ *testing.T, b *companion) { b.pact = &bargain{} },
		"主人給的":    func(_ *testing.T, b *companion) { b.bag[len(b.bag)-1].gift = true },
		"主人要的":    func(_ *testing.T, b *companion) { b.errand.item = boneID },
		"放魔法要用的": func(t *testing.T, b *companion) {
			b.lose(960)
			for _, group := range buffGroups {
				if s := b.crew.book.skills.Get(group[0]); b.crew.book.stuff[int32(s.ItemConsumeID)] {
					b.teach(s.SkillID)
					b.give(t, 960, int32(s.ItemConsumeID), 20, " (20)")
					return
				}
			}
			t.Fatal("沒有要用材料的輔助魔法")
		},
		"藥水不是材料":  func(t *testing.T, b *companion) { b.lose(960); b.give(t, 960, healPotionID, 20, " (20)") },
		"認不出來的東西": func(_ *testing.T, b *companion) { b.bag[len(b.bag)-1].info = nil },
	} {
		t.Run(name, func(t *testing.T) {
			b, now := porter(t, classKnight, 20)
			b.give(t, 960, boneID, 20, " (20)")
			if b.pile() != 20 {
				t.Fatalf("身上有 %d 個", b.pile())
			}
			bad(t, b)
			if _, _, ok := b.stash(now); ok {
				t.Error("不該去放")
			}
		})
	}
	b, now := porter(t, classKnight, 20)
	b.parcel, b.levy, b.draw = &parcel{}, 100, 100
	if _, _, ok := b.bank(now); ok {
		t.Error("正在放材料，先不要存錢")
	}
	b.keep, b.levy = kent, 0
	b.crew.war.crown(kent, wolfName, time.Time{})
	b.crew.fund.see(wolfName, 100_000)
	b.camp = 4
	if _, _, ok := b.dole(now); ok {
		t.Error("正在放材料，先不要領錢")
	}
}

// 用不到的任務道具一件一件丟進垃圾桶：自己職業的任務要用的留著，別的職業的、沒有任何用途的都丟。
func TestThrowsAwayUselessRelics(t *testing.T) {
	b, now := porter(t, classKnight, 20)
	for i, id := range []int32{clawID, clawID, lifeID, boneID} {
		b.give(t, 960+int32(i), id, 1, "")
	}
	b.give(t, 970, huntProofID, proofMost-1, " (19)")
	b.give(t, 971, lifeID, 1, "")
	b.bag[len(b.bag)-1].gift = true
	discarded := func(pkt *packet.Writer) lot {
		if pkt == nil {
			return lot{}
		}
		if pkt.RawBytes()[0] != packet.C_OPCODE_DESTROY_ITEM {
			t.Fatal("不是丟進垃圾桶")
		}
		r := packet.NewReader(pkt.RawBytes())
		return lot{r.ReadD(), r.ReadD()}
	}
	b.hp, b.nextGrowth, b.food, b.weapon = b.maxHP, time.Time{}, 225, 1
	if got := discarded(b.takeCare(now)); got != (lot{961, 1}) {
		t.Fatalf("留一隻爪子，丟第二隻，卻是 %v", got)
	}
	if got := discarded(b.declutter(now)); got != (lot{}) {
		t.Errorf("一秒丟一件，卻又丟了 %v", got)
	}
	now = now.Add(time.Second)
	if got := discarded(b.declutter(now)); got != (lot{962, 1}) {
		t.Errorf("王族的卷軸騎士用不到，卻是 %v", got)
	}
	now = now.Add(time.Second)
	if got := discarded(b.declutter(now)); got != (lot{}) {
		t.Errorf("剩下的都要留著，卻丟了 %v", got)
	}
	b.lose(970)
	b.give(t, 970, huntProofID, proofMost, " (20)")
	if got := discarded(b.declutter(now)); got != (lot{970, proofMost}) {
		t.Errorf("狩獵的證明沒有用途，卻是 %v", got)
	}
	b.lose(970)
	now = now.Add(retryEvery)
	if got := discarded(b.declutter(now)); got != (lot{961, 1}) {
		t.Errorf("丟不掉的過一陣子再試，卻是 %v", got)
	}
	b.mode, now = modeFollow, now.Add(retryEvery)
	if got := discarded(b.declutter(now)); got != (lot{}) {
		t.Errorf("跟著主人時不要亂丟，卻丟了 %v", got)
	}
}
