package system

import (
	"fmt"
	"math"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// overflowAmounts 回傳讓「材料用量 × 數量」在 int32 溢位的數量。
func overflowAmounts(recipe *data.CraftRecipe) []int32 {
	amounts := []int32{math.MaxInt32, 1 << 30}
	for _, m := range recipe.Materials {
		if m.Amount > 1 {
			amounts = append(amounts, int32((int64(1)<<31)/int64(m.Amount))+1, int32((int64(1)<<32)/int64(m.Amount))+1)
		}
	}
	return amounts
}

// TestCraftHugeAmountWithoutMaterials 客戶端送出極大數量時，沒有材料不得產出任何東西。
func TestCraftHugeAmountWithoutMaterials(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	craft := w.deps.Craft.(*CraftSystem)

	var recipes []*data.CraftRecipe
	for npcID := int32(1); npcID < 200000; npcID++ {
		recipes = append(recipes, w.deps.ItemMaking.GetByNpcID(npcID)...)
	}
	if len(recipes) == 0 {
		t.Fatal("沒有製作配方")
	}
	// 成品沒有重量的配方：不會被負重檢查擋下
	recipes = append(recipes, &data.CraftRecipe{
		Action:    "weightless",
		Items:     []data.CraftOutput{{ItemID: world.AdenaItemID, Amount: 1}},
		Materials: []data.CraftMaterial{{ItemID: 40044, Amount: 4}},
	})

	bad := 0
	for _, recipe := range recipes {
		if len(recipe.Materials) == 0 {
			continue
		}
		for _, amount := range overflowAmounts(recipe) {
			resetPlayer(p, 0)
			p.Level = 90
			craft.ExecuteCraft(p.Session, p, nil, recipe, amount)
			w.drain()
			if len(p.Inv.Items) != 0 && bad < 10 {
				bad++
				t.Errorf("配方 %q（NPC %d）數量 %d：沒有材料卻得到 %s × %d",
					recipe.Note, recipe.NpcID, amount, p.Inv.Items[0].Name, p.Inv.Items[0].Count)
			}
		}
	}
}

// TestCraftAmountPacketMustMatchNpc 批量製作不可在別的 NPC 身上使用他人的配方。
func TestCraftAmountPacketMustMatchNpc(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	recipe := w.deps.ItemMaking.GetByNpcAction(70009, "A")
	if recipe == nil {
		t.Fatal("找不到配方")
	}
	for _, m := range recipe.Materials {
		give(t, w.deps, p, m.ItemID, m.Amount*2)
	}
	other := w.npc(t, 45005, p.X+1, p.Y)
	owner := w.npc(t, 70009, p.X, p.Y+1)
	submit := func(npc *world.NpcInfo, amount int32) {
		p.PendingCraftAction = "A"
		handler.HandleHypertextInputResult(p.Session, reqBytes(npc.ID, amount, byte(0), "A"), w.deps)
		w.drain()
	}
	out := recipe.Items[0].ItemID

	submit(other, 1)
	if total(p, out) != 0 {
		t.Fatal("不屬於該 NPC 的配方不可製作")
	}
	submit(owner, 3)
	if total(p, out) != 0 {
		t.Fatal("材料只夠兩套，不可做三套")
	}
	submit(owner, 2)
	if got := total(p, out); got != 2*recipe.Items[0].Amount {
		t.Fatalf("成品數量 %d", got)
	}
	for _, m := range recipe.Materials {
		if total(p, m.ItemID) != 0 {
			t.Fatalf("材料 %d 應用完", m.ItemID)
		}
	}
}

// TestCraftRequirementsAndFailure 製作的限制條件與失敗殘留。
func TestCraftRequirementsAndFailure(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	craft := w.deps.Craft.(*CraftSystem)
	npc := w.npc(t, 70009, p.X, p.Y+1)

	base := data.CraftRecipe{
		Action: "t", NpcID: 70009, AmountInputable: true,
		Items:     []data.CraftOutput{{ItemID: 40318, Amount: 1, EnchantLvl: 0, Bless: 1}},
		Materials: []data.CraftMaterial{{ItemID: 40044, Amount: 2}},
	}
	cases := []struct {
		name  string
		setup func(r *data.CraftRecipe)
		made  bool
	}{
		{"正常", func(*data.CraftRecipe) {}, true},
		{"等級不足", func(r *data.CraftRecipe) { r.RequiredLevel = 99 }, false},
		{"職業不符", func(r *data.CraftRecipe) { r.RequiredClass = 3 }, false},
		{"職業符合", func(r *data.CraftRecipe) { r.RequiredClass = int32(p.ClassType) + 1 }, true},
		{"HP 不足", func(r *data.CraftRecipe) { r.HPConsume = 100000 }, false},
		{"MP 不足", func(r *data.CraftRecipe) { r.MPConsume = 100000 }, false},
		{"消耗 HP MP", func(r *data.CraftRecipe) { r.HPConsume, r.MPConsume = 10, 10 }, true},
		{"有獎勵並廣播", func(r *data.CraftRecipe) { r.BonusItemID, r.BonusItemCount, r.Broadcast = 40010, 2, true }, true},
	}
	for _, c := range cases {
		recipe := base
		c.setup(&recipe)
		resetPlayer(p, 1)
		give(t, w.deps, p, 40044, 2)
		craft.ExecuteCraft(p.Session, p, npc, &recipe, 1)
		w.drain()
		if made := total(p, 40318) == 1; made != c.made {
			t.Errorf("%s：製作結果 %v", c.name, made)
		}
		if left := total(p, 40044); (left == 0) != c.made {
			t.Errorf("%s：剩餘材料 %d", c.name, left)
		}
	}

	// 失敗時給殘留物；逐件判定時成敗分開計算
	for _, allInOnce := range []bool{true, false} {
		recipe := base
		recipe.SuccessRate, recipe.ResidueItemID, recipe.ResidueItemCount, recipe.AllInOnce = 1, 40010, 1, allInOnce
		var failed bool
		for i := range 200 {
			resetPlayer(p, 1)
			give(t, w.deps, p, 40044, 2*5)
			craft.ExecuteCraft(p.Session, p, npc, &recipe, 5)
			w.drain()
			if total(p, 40010) > 0 {
				failed = true
				if total(p, 40044) != 0 {
					t.Fatal(fmt.Sprint("失敗也要扣材料，第 ", i, " 次"))
				}
				break
			}
		}
		if !failed {
			t.Errorf("allInOnce=%v：1%% 成功率應出現失敗", allInOnce)
		}
	}

	// 入口：材料不足、多套時跳出數量框、單套直接製作
	recipe := base
	resetPlayer(p, 1)
	craft.HandleCraftEntry(p.Session, p, npc, &recipe, "t")
	give(t, w.deps, p, 40044, 1)
	craft.HandleCraftEntry(p.Session, p, npc, &recipe, "t")
	give(t, w.deps, p, 40044, 3)
	craft.HandleCraftEntry(p.Session, p, npc, &recipe, "t")
	if p.PendingCraftAction != "t" || total(p, 40318) != 0 {
		t.Fatalf("多套材料應先詢問數量 pending=%q", p.PendingCraftAction)
	}
	recipe.AmountInputable = false
	craft.HandleCraftEntry(p.Session, p, npc, &recipe, "t")
	if total(p, 40318) != 1 {
		t.Fatal("單套應直接製作")
	}
	recipe.NpcID = 1
	craft.HandleCraftEntry(p.Session, p, npc, &recipe, "t")
	if total(p, 40318) != 1 {
		t.Fatal("非指定 NPC 不可製作")
	}
}
