package system

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

const fishingPond int16 = 5300

// atPond 把角色移到釣魚池邊，回傳釣得到魚的水面座標。
func (w *fullWorld) atPond(t *testing.T, p *world.PlayerInfo) (x, y int32) {
	t.Helper()
	pond := w.deps.Fishing.(*FishingSystem).inPond
	for y := int32(32704); y <= 32959; y++ {
		for x := int32(32640); x <= 32895; x++ {
			if pond(fishingPond, x, y) {
				w.deps.World.UpdatePosition(p.SessionID, x+fishingReach, y, fishingPond, 6)
				return x, y
			}
		}
	}
	t.Fatal("釣魚池裡找不到水面")
	return 0, 0
}

func TestFishingRequirements(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	bait := give(t, w.deps, p, fishingBait, 5)
	x, y := w.atPond(t, p)
	cast := func(x, y int32) [][]byte {
		w.drain()
		w.deps.Fishing.StartFishing(p, x, y)
		return drainSkillTestPackets(p.Session)
	}
	for _, c := range []struct {
		name  string
		setup func()
		x, y  int32
		msg   uint16
	}{
		{"不在釣魚池", func() { p.MapID = sweepMap }, x, y, msgCannotFish},
		{"變身中", func() { p.TempCharGfx = 95 }, x, y, msgNoPolyHere},
		{"點到岸上", func() {}, 32640, 32704, msgCannotFish},
		{"拋太遠", func() { p.X++ }, x, y, msgCannotFish},
		{"沒有餌", func() { p.Inv = world.NewInventory() }, x, y, msgNoBait},
	} {
		saved := *p
		c.setup()
		if got := cast(c.x, c.y); p.Fishing || !hasServerMessage(got, c.msg) {
			t.Errorf("%s：開始釣魚=%v，沒有說明原因", c.name, p.Fishing)
		}
		*p = saved
	}
	if bait.Count != 5 {
		t.Fatalf("沒釣成不能扣餌，剩 %d", bait.Count)
	}

	if cast(x, y); !p.Fishing || p.FishX != x || p.FishY != y || bait.Count != 4 {
		t.Fatalf("應開始釣魚並用掉一個餌：%v (%d,%d) 餌 %d", p.Fishing, p.FishX, p.FishY, bait.Count)
	}
	if cast(x, y); bait.Count != 4 {
		t.Error("已經在釣就不再扣餌")
	}
}

func TestFishingKeepsGoingUntilOutOfBait(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	give(t, w.deps, p, fishingBait, 30)
	x, y := w.atPond(t, p)
	exp := p.Exp
	buffs := NewBuffTickSystem(w.deps.World, w.deps)
	var packets, last [][]byte // last 是最近一次收竿時的訊息
	ticks, stops := 0, 0
	for p.Inv.FindByItemID(fishingBait) != nil || p.Fishing {
		if !p.Fishing { // 釣到閃爍的鱗片會停下來，再拋一次
			w.deps.Fishing.StartFishing(p, x, y)
			stops++
		}
		buffs.Update(0)
		sent := drainSkillTestPackets(p.Session)
		packets = append(packets, sent...)
		if !p.Fishing {
			last = sent
		}
		if ticks++; ticks > 31*14*statusTicksPerSec {
			t.Fatal("一直沒有釣完")
		}
	}
	if shortest := 30 * 10 * statusTicksPerSec; ticks < shortest {
		t.Errorf("30 個餌只花了 %d tick，至少要 %d", ticks, shortest)
	}
	caught := 0
	for _, it := range p.Inv.Items {
		caught += int(it.Count)
	}
	if caught < 20 || p.Exp <= exp || !hasServerMessage(packets, msgItemObtained) {
		t.Errorf("30 個餌釣到 %d 個東西，經驗 %d→%d", caught, exp, p.Exp)
	}
	// 最後一個餌剛好釣到鱗片時，是因為鱗片收竿，不會說沒有餌
	if !hasServerMessage(last, msgNoBait) && !hasServerMessage(last, msgCaughtScale) {
		t.Error("收竿時沒有說明原因")
	}
}

func TestFishingStops(t *testing.T) {
	w := newFullWorld(t)
	p, viewer := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	give(t, w.deps, p, fishingBait, 50)
	x, y := w.atPond(t, p)
	w.deps.World.UpdatePosition(viewer.SessionID, p.X+1, p.Y, fishingPond, 0)
	fishing := w.deps.Fishing.(*FishingSystem)
	for _, c := range []struct {
		name  string
		setup func()
	}{
		{"走開", func() { p.X += 3 }},
		{"倒下", func() { p.Dead = true }},
		{"被傳走", func() { p.MapID = sweepMap }},
	} {
		px, mapID := p.X, p.MapID
		if fishing.StartFishing(p, x, y); !p.Fishing {
			t.Fatalf("%s：沒有開始釣魚", c.name)
		}
		c.setup()
		if fishing.Tick(p); p.Fishing {
			t.Errorf("%s之後應該收竿", c.name)
		}
		p.X, p.MapID, p.Dead = px, mapID, false
	}

	w.drain()
	fishing.StartFishing(p, x, y)
	if !hasFishingActionPacket(drainSkillTestPackets(viewer.Session), p.CharID) {
		t.Error("旁邊的人要看到釣魚動作")
	}
	fishing.StopFishing(p)
	viewer.ShowID = 99
	w.drain()
	fishing.StartFishing(p, x, y)
	if hasFishingActionPacket(drainSkillTestPackets(viewer.Session), p.CharID) {
		t.Error("不同副本的人不該看到釣魚動作")
	}
}

func TestFishingCatch(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.atPond(t, p)
	fishing := w.deps.Fishing.(*FishingSystem)
	land := func(itemID int32) (bool, [][]byte) {
		w.drain()
		return fishing.land(p, itemID), drainSkillTestPackets(p.Session)
	}
	for _, r := range fishingRewards {
		if w.deps.Items.Get(r.itemID) == nil {
			t.Errorf("道具表沒有 %d", r.itemID)
		}
		if fishCaught(r.below-1) != r.itemID {
			t.Errorf("擲出 %d 應釣到 %d", r.below-1, r.itemID)
		}
	}
	if fishCaught(1) != 41296 || fishCaught(204) != 0 || fishCaught(fishingRoll) != 0 {
		t.Error("最小要釣到鯛魚，204 以上釣不到東西")
	}
	if goOn, got := land(0); !goOn || !hasServerMessage(got, msgNoCatch) {
		t.Error("沒釣到可以繼續釣")
	}
	if goOn, got := land(fishingScale); goOn || !hasServerMessage(got, msgCaughtScale) || p.Inv.FindByItemID(fishingScale) == nil {
		t.Error("釣到閃爍的鱗片就停下來")
	}

	p.Fishing = true
	give(t, w.deps, p, 41293, 1)
	for p.Inv.Size() < world.MaxInventorySize {
		p.Inv.AddItem(1, 1, "短劍", 0, 0, false, 1)
	}
	if goOn, _ := land(41305); goOn {
		t.Error("拿不下就要停下來")
	}
	ground := w.deps.World.GetNearbyGroundItemsInShow(p.X, p.Y, p.MapID, p.ShowID)
	if len(ground) != 1 || ground[0].ItemID != 41305 || ground[0].X != p.X || ground[0].Y != p.Y {
		t.Fatalf("拿不下的東西要掉在腳邊：%+v", ground)
	}
	p.Inv = world.NewInventory()
	if w.deps.ItemGround.PickupItem(p.Session, p, ground[0].ID); p.Inv.FindByItemID(41305) == nil {
		t.Error("掉在腳邊的東西撿得起來")
	}

	if tooHeavyMessage(p) != msgFishTooHeavy || tooHeavyMessage(&world.PlayerInfo{}) != msgTooHeavy {
		t.Error("釣魚時背不動有自己的說法")
	}
}

// 連續中魔法：間隔越短減越多，超過 2 秒就不減。
func TestMagicDamageFades(t *testing.T) {
	for _, c := range []struct {
		name     string
		since    time.Duration
		min, max int32
	}{
		{"同時", 0, 300, 305},
		{"隔 1 秒", time.Second, 600, 605},
		{"隔 2 秒", 2 * time.Second, 900, 900},
		{"很久以前", time.Hour, 900, 900},
	} {
		p := &world.PlayerInfo{}
		if fadeMagic(p, 900) != 900 {
			t.Fatal("第一下不減")
		}
		p.MagicHitAt = p.MagicHitAt.Add(-c.since)
		if got := fadeMagic(p, 900); got < c.min || got > c.max {
			t.Errorf("%s：%d，應在 %d～%d", c.name, got, c.min, c.max)
		}
	}
	p := &world.PlayerInfo{}
	if fadeMagic(p, 0) != 0 || !p.MagicHitAt.IsZero() {
		t.Error("沒有傷害不算中了一下")
	}
	if fadeMagic(p, 1); fadeMagic(p, 1) != 0 {
		t.Error("減到不足 1 就沒有傷害")
	}
}

// 自動分配隊伍：數量夠每人一份就平均分。
func TestAutoShareSplitsStacksEvenly(t *testing.T) {
	w := newFullWorld(t)
	killer, mate := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	w.deps.World.Parties.CreateParty(killer.CharID, mate.CharID, world.PartyTypeAutoShare)
	killer.PartyID, mate.PartyID = killer.CharID, killer.CharID
	path := filepath.Join(t.TempDir(), "drops.yaml")
	yaml := "drops:\n  - mob_id: 45005\n    items:\n      - {item_id: 40308, min: 101, max: 101, chance: 1000000}\n"
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	if w.deps.Drops, err = data.LoadDropTable(path); err != nil {
		t.Fatal(err)
	}
	w.deps.Config.Rates.GoldRate, w.deps.Config.Rates.DropRate = 1, 1
	mob := w.npc(t, 45005, killer.X, killer.Y+1)
	gold := func(p *world.PlayerInfo) int32 {
		if a := p.Inv.FindByItemID(world.AdenaItemID); a != nil {
			return a.Count
		}
		return 0
	}
	w.deps.ItemUse.GiveDrops(killer, mob)
	if a, b := gold(killer), gold(mate); a+b != 101 || min(a, b) != 50 {
		t.Errorf("101 金幣兩人分到 %d、%d", a, b)
	}
}

// 受傷後飛在天上的怪物看到地上的食物會飛下來撿。
func TestFlyingMonsterSwoopsForFood(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	p.X -= 5
	sight := NewVisibilitySystem(w.deps.World, w.deps)
	bird := w.npc(t, 45321, p.X+5, p.Y)
	bird.Agro, bird.Behavior = false, world.NpcBehavior{}
	drop := func(itemID int32) *world.GroundItem {
		g := &world.GroundItem{ID: world.NextGroundItemID(), ItemID: itemID, Count: 1, X: bird.X + 1, Y: bird.Y, MapID: bird.MapID, TTL: 1000}
		w.deps.World.AddGroundItem(g)
		return g
	}
	fly := func(hp int32) bool {
		setNpcHidden(bird, world.NpcHiddenFly, 4)
		bird.HP, bird.PickupID = hp, 0
		return sight.approachHiddenNpc(p, bird)
	}
	if fly(1) {
		t.Error("地上沒有東西不會下來")
	}
	sword := drop(4)
	if fly(1) {
		t.Error("對武器沒有興趣")
	}
	w.deps.World.RemoveGroundItem(sword.ID)
	meat := drop(40056)
	if fly(bird.MaxHP) {
		t.Error("沒受傷的不會被食物引下來")
	}
	p.Invisible = true
	if fly(1) {
		t.Error("附近沒有看得到的人時不動")
	}
	p.Invisible = false
	w.drain()
	if !fly(1) || bird.HiddenStatus != world.NpcHiddenNone || bird.PickupID != meat.ID {
		t.Fatalf("應該飛下來撿肉：狀態 %d 目標 %d", bird.HiddenStatus, bird.PickupID)
	}
	if w.tick(20); w.deps.World.GetGroundItem(meat.ID) != nil || len(bird.Held) != 1 {
		t.Error("肉要被撿走")
	}
	drop(40056)
	if w.tick(20); len(bird.Held) != 1 {
		t.Error("平常不撿東西的怪物撿完就好，不會再撿別的")
	}
}
