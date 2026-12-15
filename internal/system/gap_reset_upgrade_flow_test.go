package system

// 重置時每一種屬性加點與直接完成，以及升級合成的各種材料情況。

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

func TestCharResetEveryStatAndDirectFinish(t *testing.T) {
	s, deps, p, _ := newResetFlow(t)
	sess := p.Session
	p.ElixirStats = 0 // 沒有萬能藥點數，按完成就直接結束
	d := deps.Scripting.GetCharCreateData(1)
	s.Start(sess, p)
	s.ResetStage1(sess, p, int16(d.BaseSTR)+int16(d.BonusAmount), int16(d.BaseINT), int16(d.BaseWIS), int16(d.BaseDEX), int16(d.BaseCON), int16(d.BaseCHA))
	for range 4 {
		s.ResetStage2(sess, p, 7)
	}
	before := p.ResetStats
	for _, stat := range []byte{2, 3, 4, 5, 6} {
		s.ResetStage2(sess, p, stat)
	}
	after := p.ResetStats
	if after.Intel != before.Intel+1 || after.Wis != before.Wis+1 || after.Dex != before.Dex+1 || after.Con != before.Con+1 || after.Cha != before.Cha+1 {
		t.Fatalf("每種屬性各加一點：%+v → %+v", before, after)
	}
	target := p.ResetMaxLevel
	for level := p.ResetTempLevel; level < target; level++ {
		s.ResetStage2(sess, p, 0)
	}
	s.ResetStage2(sess, p, 8)
	drainSkillTestPackets(sess)
	if p.InCharReset || p.Level != target {
		t.Fatalf("應直接完成：重置中=%v 等級=%d", p.InCharReset, p.Level)
	}
}

func TestNpcUpgradeConsumesAndRefuses(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	s := w.deps.NpcSvc.(*NpcServiceSystem)
	upg := &data.ItemUpgrade{
		UpgradeChance: 100, NewItemID: 35, MainItemID: 40010, MainItemCount: 2,
		NeedItemIDs: []int32{40011, 40012, 40013}, NeedCounts: []int32{1, 3},
		PlusItemIDs: []int32{40014, 40015, 40016}, PlusCounts: []int32{1, 1}, PlusAddChance: []int{10, 10},
	}
	reset := func() {
		p.Inv = world.NewInventory()
		w.drain()
	}
	run := func() { s.NpcUpgrade(p.Session, p, upg); w.drain() }

	reset()
	run() // 沒有主材料
	give(t, w.deps, p, 40010, 1)
	run() // 主材料不足
	give(t, w.deps, p, 40010, 1)
	run() // 缺需求材料
	give(t, w.deps, p, 40011, 1)
	give(t, w.deps, p, 40012, 2)
	run() // 需求材料數量不足
	if total(p, 40010) != 2 || total(p, 35) != 0 {
		t.Fatal("材料不足不可消耗或給物")
	}
	give(t, w.deps, p, 40012, 1)
	give(t, w.deps, p, 40014, 5) // 加成材料只用一份
	give(t, w.deps, p, 40015, 1)
	run()
	if total(p, 35) != 1 || total(p, 40010) != 0 || total(p, 40011) != 0 || total(p, 40012) != 0 || total(p, 40014) != 4 || total(p, 40015) != 0 {
		t.Fatalf("劍=%d 主=%d 需求=%d/%d 加成=%d/%d", total(p, 35), total(p, 40010), total(p, 40011), total(p, 40012), total(p, 40014), total(p, 40015))
	}

	// 背包滿了不收材料
	reset()
	give(t, w.deps, p, 40010, 2)
	give(t, w.deps, p, 40011, 1)
	give(t, w.deps, p, 40012, 3)
	for id := int32(100); !p.Inv.IsFull() && id < 90000; id++ {
		if info := w.deps.Items.Get(id); info != nil && !info.Stackable && id != 35 {
			p.Inv.AddItem(id, 1, info.Name, info.InvGfx, info.Weight, false, 1)
		}
	}
	run()
	if total(p, 40010) != 2 {
		t.Fatal("背包已滿不可扣材料")
	}

	// 失敗分支：依刪除機率顯示不同結果
	reset()
	fail := *upg
	fail.UpgradeChance = 0
	for _, deleteChance := range []int{0, 100} {
		for _, html := range []string{"", "ng"} {
			fail.DeleteChance, fail.FailureHTML, fail.DeleteHTML = deleteChance, html, html
			give(t, w.deps, p, 40010, 2)
			give(t, w.deps, p, 40011, 1)
			give(t, w.deps, p, 40012, 3)
			s.NpcUpgrade(p.Session, p, &fail)
			w.drain()
			if total(p, 35) != 0 || total(p, 40010) != 0 {
				t.Fatal("失敗不給物品、材料已消耗")
			}
		}
	}
	ok := *upg
	ok.SuccessHTML = "ok"
	give(t, w.deps, p, 40010, 2)
	give(t, w.deps, p, 40011, 1)
	give(t, w.deps, p, 40012, 3)
	s.NpcUpgrade(p.Session, p, &ok)
}
