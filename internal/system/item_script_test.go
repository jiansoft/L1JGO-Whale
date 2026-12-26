package system

import (
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// use 讓玩家對 target 使用道具；target 為 nil 代表直接使用。
func (w *fullWorld) use(t *testing.T, p *world.PlayerInfo, item, target *world.InvItem) {
	t.Helper()
	var objID int32
	if target != nil {
		objID = target.ObjectID
	}
	if !w.deps.NpcScript.UseItemScript(p.Session, p, item, w.deps.Items.Get(item.ItemID), objID) {
		t.Fatalf("道具 %d 沒有設定效果", item.ItemID)
	}
	w.drain()
}

// TestItemScriptData 檢查設定裡的道具、怪物、變身與狀態都存在。
func TestItemScriptData(t *testing.T) {
	w := newFullWorld(t)
	scripts := w.deps.NpcScripts
	item := func(id int32) {
		if w.deps.Items.Get(id) == nil {
			t.Errorf("道具 %d 不存在", id)
		}
	}
	used := 0
	scripts.Walk(func(root, n *data.NpcScript) {
		if len(root.ItemIDs) == 0 {
			return
		}
		used++
		for _, id := range root.ItemIDs {
			item(id)
			if n.Bless != nil {
				if _, ok := statusEffects[id]; !ok {
					t.Errorf("道具 %d 沒有狀態設定", id)
				}
			}
		}
		for _, it := range slices.Concat(n.Give, n.Take) {
			item(it.ItemID)
		}
		if n.Special != "" && itemSpecials[n.Special] == nil {
			t.Errorf("道具 %v 的特殊效果 %q 不存在", root.ItemIDs, n.Special)
		}
		if n.Summon != nil && w.deps.Npcs.Get(n.Summon.NpcID) == nil {
			t.Errorf("道具 %v 召喚的怪物 %d 不存在", root.ItemIDs, n.Summon.NpcID)
		}
		if n.Poly != nil {
			if poly := w.deps.Polys.GetByID(n.Poly.PolyID); poly == nil || !poly.IsMatchCause(n.Poly.Cause) {
				t.Errorf("道具 %v 的變身 %d 無效", root.ItemIDs, n.Poly.PolyID)
			}
		}
		if to := n.Teleport; to != nil && w.deps.MapData.GetInfo(to.MapID) == nil {
			t.Errorf("道具 %v 傳送到不存在的地圖 %d", root.ItemIDs, to.MapID)
		}
	})
	if used < 200 {
		t.Fatalf("只有 %d 個節點", used)
	}
	combines := 0
	for id := int32(40000); id < 50000; id++ {
		seen := map[int32]bool{}
		for _, c := range scripts.Combines(id) {
			combines++
			item(c.ItemID)
			item(c.Target)
			item(c.Result)
			if seen[c.Target] {
				t.Errorf("道具 %d 對 %d 的合成重複", id, c.Target)
			}
			seen[c.Target] = true
			if c.Chance > 0 && c.FailMsg == 0 {
				t.Errorf("道具 %d 會失敗但沒有訊息", id)
			}
		}
	}
	if combines < 150 {
		t.Fatalf("只有 %d 種合成", combines)
	}
}

// TestEveryItemScriptRuns 在有材料與沒材料的情況下使用每個道具，數量不可出現負數。
func TestEveryItemScriptRuns(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for id := int32(40000); id < 150000; id++ {
		combines := w.deps.NpcScripts.Combines(id)
		if w.deps.NpcScripts.ForItem(id) == nil && combines == nil {
			continue
		}
		for round := range int32(2) {
			resetPlayer(p, int16(id%7))
			p.Str, p.Con = 100, 100
			p.X, p.Y, p.MapID = sweepX, sweepY, sweepMap
			it := give(t, w.deps, p, id, 1)
			give(t, w.deps, p, 40318, 1)
			give(t, w.deps, p, 41246, 300*round+10)
			if combines == nil {
				w.use(t, p, it, nil)
			}
			for _, c := range combines {
				w.use(t, p, give(t, w.deps, p, id, 1), give(t, w.deps, p, c.Target, 1))
			}
			for _, left := range p.Inv.Items {
				if left.Count <= 0 {
					t.Fatalf("使用道具 %d 後 %d 的數量是 %d", id, left.ItemID, left.Count)
				}
			}
		}
	}
}

func TestCombineItems(t *testing.T) {
	const tool, target, result = 40925, 40987, 41173
	tests := []struct {
		name   string
		c      data.ItemCombine
		setup  func(target *world.InvItem)
		target int32 // 剩下的目標數量
		tool   int32
		result int32
	}{
		{"必定成功", data.ItemCombine{OkMsg: 443}, nil, 0, 0, 1},
		{"失敗時兩件都消失", data.ItemCombine{Chance: -1, FailMsg: 158}, nil, 0, 0, 0},
		{"失敗時保留目標", data.ItemCombine{Chance: -1, Keep: true, FailMsg: 447, FailItem: true}, nil, 1, 0, 0},
		{"裝備中的不能用", data.ItemCombine{}, func(it *world.InvItem) { it.Equipped = true }, 1, 1, 0},
		{"用在別的道具上", data.ItemCombine{}, func(it *world.InvItem) { it.ItemID = 40988 }, 0, 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newFullWorld(t)
			p := w.player(t, 1, "甲")
			tt.c.ItemID, tt.c.Target, tt.c.Result = tool, target, result
			var err error
			if w.deps.NpcScripts, err = data.NewNpcScriptTable(data.NpcScriptFile{Combines: []data.ItemCombine{tt.c}}); err != nil {
				t.Fatal(err)
			}
			it, on := give(t, w.deps, p, tool, 1), give(t, w.deps, p, target, 1)
			if tt.setup != nil {
				tt.setup(on)
			}
			w.use(t, p, it, on)
			if a, b, c := countOf(p, target), countOf(p, tool), countOf(p, result); a != tt.target || b != tt.tool || c != tt.result {
				t.Fatalf("目標 %d、道具 %d、成品 %d", a, b, c)
			}
		})
	}

	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	it, on := give(t, w.deps, p, 47041, 1), give(t, w.deps, p, 47042, 1)
	for p.Inv.Size() < world.MaxInventorySize {
		give(t, w.deps, p, 4, 1).Weight = 0
	}
	w.use(t, p, it, on)
	if countOf(p, 47041) != 1 || countOf(p, 47042) != 1 {
		t.Fatal("背包滿時不可消耗材料")
	}
}

func TestSealAndUnseal(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	sword, potion := give(t, w.deps, p, 5, 1), give(t, w.deps, p, 40010, 1)
	collar := give(t, w.deps, p, petCollarNormal, 1)
	before := sword.Bless
	lock, unlock := give(t, w.deps, p, 41426, 10), give(t, w.deps, p, 41427, 10)
	unknown := &world.InvItem{ObjectID: 999999, ItemID: 1 << 30, Count: 1}
	p.Inv.Items = append(p.Inv.Items, unknown)

	for _, tt := range []struct {
		name         string
		item, target *world.InvItem
		sealed, ok   bool
	}{
		{"還沒封印的不能解封", unlock, sword, false, false},
		{"封印武器", lock, sword, true, true},
		{"不能重複封印", lock, sword, true, false},
		{"解除封印", unlock, sword, false, true},
		{"項圈可以封印", lock, collar, true, true},
		{"藥水不能封印", lock, potion, false, false},
		{"未知道具不能封印", lock, unknown, false, false},
	} {
		count := tt.item.Count
		w.use(t, p, tt.item, tt.target)
		if tt.target.Bless >= 128 != tt.sealed || tt.item.Count == count == tt.ok {
			t.Errorf("%s：祝福 %d，卷軸 %d→%d", tt.name, tt.target.Bless, count, tt.item.Count)
		}
	}
	w.use(t, p, lock, nil)
	if sword.Bless != before || lock.Count != 8 {
		t.Fatalf("解封後要回到原本的祝福狀態 %d→%d，卷軸剩 %d", before, sword.Bless, lock.Count)
	}
}

func TestUncurseScroll(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	var cursed int32
	for id := int32(cursedItemOffset + 1); id < cursedItemOffset+99999 && cursed == 0; id++ {
		if a, b := w.deps.Items.Get(id), w.deps.Items.Get(id-cursedItemOffset); a != nil && b != nil && a.Bless == 2 {
			cursed = id
		}
	}
	worn, bag, orphan := give(t, w.deps, p, cursed, 1), give(t, w.deps, p, cursed, 1), give(t, w.deps, p, 5, 1)
	worn.Bless, bag.Bless, orphan.Bless = 2, 130, 2
	worn.Equipped = true
	w.use(t, p, give(t, w.deps, p, 40119, 1), nil)
	if worn.ItemID != cursed-cursedItemOffset || worn.Bless != 1 || bag.ItemID != cursed {
		t.Fatalf("只解除裝備中的詛咒：%d/%d、%d", worn.ItemID, worn.Bless, bag.ItemID)
	}
	w.use(t, p, give(t, w.deps, p, 140119, 1), nil)
	if bag.ItemID != cursed-cursedItemOffset || bag.Bless != 129 || orphan.ItemID != 5 {
		t.Fatalf("受祝福的卷軸解除全部，並保留封印：%d/%d", bag.ItemID, bag.Bless)
	}
}

func TestClanHomeScroll(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	clan := &world.ClanInfo{ClanID: 5, Members: map[int32]*world.ClanMember{}}
	w.deps.World.Clans.AddClan(clan)
	scroll := give(t, w.deps, p, 40124, 10)
	house := w.deps.Houses.Get(262145)
	for _, tt := range []struct {
		name                 string
		clanID, castle, home int32
		x                    int32
	}{
		{"沒有血盟就回村", 0, 0, 0, 0}, {"血盟小屋", 5, 0, 262145, house.HomeX}, {"城堡優先", 5, 2, 262145, 32800},
	} {
		p.ClanID, clan.HasCastle, clan.HasHouse = tt.clanID, tt.castle, tt.home
		p.ScrollTPTick = 0
		w.deps.World.UpdatePosition(p.SessionID, sweepX, sweepY, sweepMap, 0)
		count := scroll.Count
		w.use(t, p, scroll, nil)
		if tt.x == 0 && p.ScrollTPTick == 0 || tt.x != 0 && p.X != tt.x || scroll.Count != count-1 {
			t.Errorf("%s：x=%d 回村計時=%d 卷軸 %d→%d", tt.name, p.X, p.ScrollTPTick, count, scroll.Count)
		}
	}

	p.MapID = 34 // 不能離開的地圖
	if info := w.deps.MapData.GetInfo(p.MapID); info == nil || info.Escapable {
		t.Fatalf("測試需要不能離開的地圖：%+v", info)
	}
	count := scroll.Count
	p.ScrollTPTick = 0
	w.use(t, p, scroll, nil)
	w.deps.ItemUse.UseHomeScroll(p.Session, p, scroll)
	w.deps.ItemUse.UseFixedTeleportScroll(p.Session, p, scroll, &data.ItemInfo{LocX: 1})
	if scroll.Count != count || p.ScrollTPTick != 0 {
		t.Fatal("不能離開的地圖不可使用傳送卷軸")
	}
	p.AccessLevel = 200
	if !canEscape(w.deps, p) {
		t.Fatal("GM 不受限制")
	}
}

func TestSummonItems(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	resetPlayer(p, 4)
	p.X, p.Y, p.MapID = 32620, 32641, 4
	list := give(t, w.deps, p, 40557, 1)
	find := func() *world.NpcInfo {
		for _, n := range w.deps.World.NpcList() {
			if n.NpcID == 45883 {
				return n
			}
		}
		return nil
	}
	w.use(t, p, list, nil)
	w.use(t, p, list, nil)
	target := find()
	if target == nil || w.deps.World.NpcCount() != 1 {
		t.Fatalf("同時只能召喚一隻，目前 %d 隻", w.deps.World.NpcCount())
	}
	respawn := NewNpcRespawnSystem(w.deps.World, w.deps.MapData, w.deps)
	target.LifeTicks = 2
	respawn.Update(0)
	if find() == nil {
		t.Fatal("時間還沒到")
	}
	respawn.Update(0)
	if find() != nil {
		t.Fatal("時間到了應消失")
	}
	w.use(t, p, list, nil)
	killed := find()
	handleNpcDeath(killed, p, w.deps.World.GetNearbyPlayers(p.X, p.Y, p.MapID, 0), w.deps)
	for range 51 {
		respawn.Update(0)
	}
	if find() != nil {
		t.Fatal("打倒後屍體消失就要移出世界")
	}
	summonNear(w.deps, p, &data.NpcScriptSummon{NpcID: 1 << 30})
	if w.deps.World.NpcCount() != 0 {
		t.Fatal("未知怪物不召喚")
	}
	w.drain()
}

// TestIllusionistFindsRiftFragment 幻術士用碎片拼出時間水晶球，召喚時空裂痕，才拿得到 45 級試煉的碎片。
func TestIllusionistFindsRiftFragment(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	resetPlayer(p, 6)
	p.X, p.Y, p.MapID = sweepX, sweepY, 4
	w.use(t, p, give(t, w.deps, p, 49198, 1), give(t, w.deps, p, 49197, 1))
	w.use(t, p, give(t, w.deps, p, 49199, 1), p.Inv.FindByItemID(49200))
	w.use(t, p, p.Inv.FindByItemID(49201), nil)
	npcs := w.deps.World.NpcList()
	if len(npcs) != 1 || npcs[0].NpcID != 81254 || countOf(p, 49201) != 0 {
		t.Fatalf("應召喚時空裂痕並消耗水晶球：%d 隻", len(npcs))
	}
	if !slices.ContainsFunc(w.deps.Drops.Get(81254), func(d data.DropItem) bool { return d.ItemID == 49202 }) {
		t.Fatal("時空裂痕應掉落邪念碎片")
	}
}

func TestStatusEffects(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	hp, mr := p.MaxHP, p.MR
	give(t, w.deps, p, 41246, 1000)
	stone := give(t, w.deps, p, itemMeleeStone1+8, 1)
	w.use(t, p, stone, nil)
	if p.MaxHP != hp+100 || p.Str != 19 || countOf(p, 41246) != 700 || countOf(p, stone.ItemID) != 1 {
		t.Fatalf("9 階近戰附魔石 MaxHP=%d Str=%d 結晶=%d", p.MaxHP, p.Str, countOf(p, 41246))
	}
	w.use(t, p, stone, nil)
	if countOf(p, 41246) != 700 {
		t.Fatal("冷卻中不可再次使用")
	}
	for i, want := range []int32{1, 3} {
		w.use(t, p, give(t, w.deps, p, itemDefenseStone1+7+int32(i), 1), nil)
		if got := stoneDmgReduction(p); got != want || p.MaxHP != hp {
			t.Fatalf("防禦附魔石減免 %d，預期 %d；附魔石不可並存（MaxHP=%d）", got, want, p.MaxHP)
		}
	}
	if p.MR != mr+20 {
		t.Fatalf("魔防 %d→%d", mr, p.MR)
	}

	if expPotionRate(p) != 1 {
		t.Fatal("沒有喝藥水時不加成")
	}
	for id, want := range map[int32]float64{47000: 2.5, 47004: 3.5, itemBattlePotion: 1.2} {
		w.use(t, p, give(t, w.deps, p, id, 1), nil)
		if got := expPotionRate(p); got != want || countOf(p, id) != 0 {
			t.Errorf("道具 %d 的經驗倍率 %v，預期 %v", id, got, want)
		}
	}

	w.use(t, p, give(t, w.deps, p, itemHolyWater, 1), nil)
	w.use(t, p, give(t, w.deps, p, itemHolyMithril, 1), nil)
	w.use(t, p, give(t, w.deps, p, itemHolyEvaWater, 1), nil)
	if p.HasBuff(itemHolyWater) || !p.HasBuff(itemHolyMithril) || countOf(p, itemHolyEvaWater) != 1 {
		t.Fatal("聖水與米索莉粉只能擇一，伊娃的聖水不能同時使用")
	}

	p.AddBuff(&world.ActiveBuff{SkillID: 148, TicksLeft: 100})
	w.use(t, p, give(t, w.deps, p, itemMazuBless, 1), nil)
	if p.HasBuff(148) || !p.HasBuff(itemMazuBless) {
		t.Fatal("媽祖的祝福要取代火焰武器")
	}
	w.deps.Skill.ApplyGMBuff(p, 148)
	if p.HasBuff(itemMazuBless) {
		t.Fatal("火焰武器要取代媽祖的祝福")
	}
}

func TestSmallItemEffects(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.use(t, p, give(t, w.deps, p, 41345, 1), nil)
	if p.PoisonType != 1 {
		t.Error("酸性液體應中毒")
	}
	live := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, X: p.X, Y: p.Y, MapID: p.MapID, Status: world.PetStatusAggressive, Food: world.PetFoodNew}
	dead := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, X: p.X, Y: p.Y, MapID: p.MapID, Dead: true}
	w.deps.World.AddPet(live)
	w.deps.World.AddPet(dead)
	w.use(t, p, give(t, w.deps, p, 40315, 1), nil)
	if live.Status != world.PetStatusWhistle || dead.Status != 0 || countOf(p, 40315) != 1 {
		t.Error("哨子應叫回活著的寵物，而且不會消失")
	}
	flute := give(t, w.deps, p, 40493, 1)
	w.use(t, p, flute, nil)
	w.npc(t, 70850, p.X, p.Y+1)
	w.use(t, p, flute, nil)
	if countOf(p, 88) != 1 || countOf(p, 40493) != 0 {
		t.Error("在潘的身邊吹笛子應換到角笛")
	}

	eye := give(t, w.deps, p, floatingEyeMeat, 2)
	w.deps.ItemUse.UseConsumable(p.Session, p, eye, w.deps.Items.Get(eye.ItemID))
	w.deps.ItemUse.UseConsumable(p.Session, p, give(t, w.deps, p, 40063, 1), w.deps.Items.Get(40063))
	if !p.HasBuff(skillStatusFloatingEye) || countOf(p, 40063) != 0 {
		t.Error("漂浮之眼的肉應有效果，巧克力可以吃")
	}

	p.AddBuff(&world.ActiveBuff{SkillID: 185, TicksLeft: 100})
	w.use(t, p, give(t, w.deps, p, 41143, 1), nil)
	if countOf(p, 41143) != 1 {
		t.Error("覺醒中不能變身，藥水不可消失")
	}
	p.Dead = true
	w.use(t, p, give(t, w.deps, p, 47000, 1), nil)
	if p.HasBuff(47000) {
		t.Error("死亡時不能使用道具")
	}
}

func TestStormWalk(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	p.X, p.Y, p.MapID = 33080, 33390, 4 // 銀騎士村的平地
	it := give(t, w.deps, p, stormWalkItem, 1)
	blocked := [2]int32{}
	for d := int32(1); d < stormWalkRange && blocked[0] == 0; d++ {
		if !w.deps.MapData.IsPassablePoint(4, p.X-d, p.Y) {
			blocked = [2]int32{p.X - d, p.Y}
		}
	}
	for _, tt := range []struct {
		name  string
		mp    int32
		x, y  int32
		moved bool
	}{
		{"太遠", 50, 33080, 33390 + stormWalkRange + 1, false},
		{"不能站的地方", 50, blocked[0], blocked[1], false},
		{"魔力不足", 9, 33081, 33391, false},
		{"移動", 50, 33081, 33391, true},
	} {
		p.MP = tt.mp
		x, y := p.X, p.Y
		w.deps.ItemUse.UseWand(p.Session, p, it, 0, int16(tt.x), int16(tt.y))
		if moved := p.X != x || p.Y != y; moved != tt.moved || (p.MP == tt.mp) == tt.moved || moved && p.X != tt.x {
			t.Errorf("%s：(%d,%d)→(%d,%d) MP=%d", tt.name, x, y, p.X, p.Y, p.MP)
		}
		w.drain()
	}
	if it.Count != 1 {
		t.Fatal("暴風疾走不會消耗")
	}
}

// 三種魔杖都是用完次數就消失（l1j-tw C_ItemUSe）。
func TestWandsDisappearWhenUsedUp(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for _, itemID := range []int32{40006, 40007, 40008, 140006, 140008} {
		wand := give(t, w.deps, p, itemID, 1)
		wand.ChargeCount = 2
		w.deps.ItemUse.UseWand(p.Session, p, wand, p.CharID, 0, 0)
		if wand.ChargeCount != 1 || p.Inv.FindByObjectID(wand.ObjectID) == nil {
			t.Fatalf("%d 還有次數時不可消失，剩 %d 次", itemID, wand.ChargeCount)
		}
		w.drain()
		w.deps.ItemUse.UseWand(p.Session, p, wand, p.CharID, 0, 0)
		if p.Inv.FindByObjectID(wand.ObjectID) != nil || !hasOpcodePacket(drainSkillTestPackets(p.Session), packet.S_OPCODE_REMOVE_INVENTORY) {
			t.Fatalf("%d 用完後應消失", itemID)
		}
	}
}

func TestDarkEntWands(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	branch, bark := give(t, w.deps, p, 40412, 3), give(t, w.deps, p, 40410, 3)
	w.deps.ItemUse.UseWand(p.Session, p, branch, 0, 0, 0)
	if w.deps.World.NpcCount() != 1 || branch.Count != 2 {
		t.Fatalf("樹枝應召喚怪物並消耗一根，怪物 %d、剩 %d", w.deps.World.NpcCount(), branch.Count)
	}
	w.deps.ItemUse.UseWand(p.Session, p, bark, 0, 0, 0)
	if bark.Count != 3 {
		t.Fatal("沒有目標時不消耗")
	}
	w.deps.ItemUse.UseWand(p.Session, p, bark, p.CharID, 0, 0)
	if bark.Count != 2 || p.TempCharGfx == 0 {
		t.Fatalf("樹皮應變身並消耗一片，剩 %d", bark.Count)
	}
	w.drain()
}
