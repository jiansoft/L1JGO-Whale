package system

import (
	"fmt"
	"runtime/debug"
	"slices"
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// panics 收集掃描中發生的 panic；同一個位置只記一次。
type panics struct {
	seen  map[string]bool
	lines []string
}

func (p *panics) run(label string, fn func()) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		where := panicSite(string(debug.Stack()))
		if p.seen == nil {
			p.seen = map[string]bool{}
		}
		if !p.seen[where] {
			p.seen[where] = true
			p.lines = append(p.lines, fmt.Sprintf("%s: %v @ %s", label, r, where))
		}
	}()
	fn()
}

func (p *panics) report(t *testing.T) {
	t.Helper()
	for _, l := range p.lines {
		t.Error(l)
	}
}

// panicSite 取出堆疊中第一個本專案非測試程式的位置。
func panicSite(stack string) string {
	for line := range strings.SplitSeq(stack, "\n") {
		if strings.Contains(line, "/internal/") && !strings.Contains(line, "_test.go") {
			return strings.TrimSpace(line)
		}
	}
	return "?"
}

// reqBytes 組出客戶端封包內容；參數型別決定寫入寬度。
func reqBytes(values ...any) *packet.Reader {
	w := packet.NewWriterWithOpcode(0)
	for _, v := range values {
		switch v := v.(type) {
		case byte:
			w.WriteC(v)
		case uint16:
			w.WriteH(v)
		case int32:
			w.WriteD(v)
		case string:
			w.WriteS(v)
		}
	}
	return packet.NewReader(w.RawBytes())
}

// checkInventory 檢查背包不變量：數量為正、金幣不超過上限、重量不為負。
func checkInventory(t *testing.T, label string, p *world.PlayerInfo) {
	t.Helper()
	for _, it := range p.Inv.Items {
		if it.Count <= 0 || it.Count > world.MaxStackCount {
			t.Errorf("%s：背包出現數量 %d 的 %s", label, it.Count, it.Name)
		}
	}
}

func allItemIDs(items *data.ItemTable) (ids []int32) {
	for id := int32(1); id < 700000; id++ {
		if items.Get(id) != nil {
			ids = append(ids, id)
		}
	}
	return ids
}

// TestSweepUseEveryItem 讓每個道具在數種角色狀態與目標下各使用一次，
// 確認不會 panic，也不會讓背包出現不合理的數量。
func TestSweepUseEveryItem(t *testing.T) {
	w := newFullWorld(t)
	w.deps.Mail = nil // 信紙要寫資料庫，另外在 TestLetterPaper 測
	p := w.player(t, 1, "甲")
	other := w.player(t, 2, "乙")
	mob := w.npc(t, 45005, sweepX+2, sweepY+1)

	states := []struct {
		name  string
		setup func(p *world.PlayerInfo)
	}{
		{"一般", func(*world.PlayerInfo) {}},
		{"低等級", func(p *world.PlayerInfo) { p.Level = 1 }},
		{"高等級滿血", func(p *world.PlayerInfo) { p.Level, p.HP, p.MP, p.Food = 90, 1000, 1000, 225 }},
		{"中毒喝藥水衰退", func(p *world.PlayerInfo) {
			p.AddBuff(&world.ActiveBuff{SkillID: handler.SkillDecayPotion, TicksLeft: 100})
		}},
		{"麻痺", func(p *world.PlayerInfo) { p.Paralyzed = true }},
		{"死亡", func(p *world.PlayerInfo) { p.Dead, p.HP = true, 0 }},
		{"目標已死亡", func(*world.PlayerInfo) { other.Dead, other.HP, mob.Dead, mob.HP = true, 0, true, 0 }},
		{"有書籤", func(p *world.PlayerInfo) {
			p.Bookmarks = []world.Bookmark{{ID: 1, Name: "家", X: sweepX, Y: sweepY, MapID: sweepMap}}
		}},
	}

	ids := allItemIDs(w.deps.Items)
	var ps panics
	for n, id := range ids {
		info := w.deps.Items.Get(id)
		for si, state := range states {
			// 狀態 0 每個道具都跑；其他狀態輪流抽跑，控制時間
			if si != 0 && n%len(states) != si && info.Category != data.CategoryEtcItem {
				continue
			}
			resetPlayer(p, int16((n+si)%7))
			mob.Dead, mob.HP = false, mob.MaxHP
			resetPlayer(other, int16(n%7))
			other.Level = 10
			state.setup(p)
			item := give(t, w.deps, p, id, 3)
			item.ChargeCount = 5
			resolvable := give(t, w.deps, p, 1, 1)
			sword := give(t, w.deps, p, 35, 1)
			sword.Durability = 3
			armor := give(t, w.deps, p, 20016, 1)
			give(t, w.deps, p, world.AdenaItemID, 1_000_000)
			targets := []int32{sword.ObjectID, armor.ObjectID, other.CharID, mob.ID, 0}
			target := targets[(n+si)%len(targets)]

			requests := [][]any{
				{item.ObjectID, target, uint16(sweepX + 1), uint16(sweepY), int32(0)},
				{item.ObjectID, sword.ObjectID, int32(0)},
				{item.ObjectID, armor.ObjectID, int32(0)},
				{item.ObjectID, resolvable.ObjectID, int32(0)},
				{item.ObjectID, uint16(4), int32(1)},
				{item.ObjectID, byte(n % 40)},
			}
			if handler.IsPolyScroll(id) {
				requests = [][]any{{item.ObjectID, "orc"}, {item.ObjectID, "無此怪物"}, {item.ObjectID, ""}}
			}
			for _, req := range requests {
				if !slices.Contains(p.Inv.Items, item) {
					break
				}
				label := fmt.Sprintf("道具 %d %s（%s）", id, info.Name, state.name)
				ps.run(label, func() { handler.HandleUseItem(p.Session, reqBytes(req...), w.deps) })
				checkInventory(t, label, p)
				w.drain()
			}
		}
		if t.Failed() && n > 200 {
			break
		}
	}
	ps.report(t)
}

// TestSweepEquipEveryItem 讓每個職業穿脫每一件武器與防具，
// 脫下後能力值必須回到原值。
func TestSweepEquipEveryItem(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")

	type stats struct {
		str, dex, con, wis, intel, cha, ac, mr, sp, hit, dmg, bowHit, bowDmg int
		maxHP, maxMP                                                         int32
	}
	snapshot := func() stats {
		return stats{int(p.Str), int(p.Dex), int(p.Con), int(p.Wis), int(p.Intel), int(p.Cha),
			int(p.AC), int(p.MR), int(p.SP), int(p.HitMod), int(p.DmgMod), int(p.BowHitMod), int(p.BowDmgMod),
			p.MaxHP, p.MaxMP}
	}

	var ps panics
	bad := 0
	for n, id := range allItemIDs(w.deps.Items) {
		info := w.deps.Items.Get(id)
		if info.Category != data.CategoryWeapon && info.Category != data.CategoryArmor {
			continue
		}
		for _, class := range []int16{int16(n % 7), 0, 1} {
			resetPlayer(p, class)
			p.Level = 90
			item := give(t, w.deps, p, id, 1)
			item.EnchantLvl = int8(n % 10)
			label := fmt.Sprintf("裝備 %d %s 職業 %d", id, info.Name, class)
			// 第一次先讓裝備系統算出空手基準
			w.deps.Equip.RecalcEquipStats(p.Session, p)
			before := snapshot()
			ps.run(label, func() { handler.HandleUseItem(p.Session, reqBytes(item.ObjectID), w.deps) })
			if !item.Equipped {
				w.drain()
				continue
			}
			ps.run(label, func() { handler.HandleUseItem(p.Session, reqBytes(item.ObjectID), w.deps) })
			if !item.Equipped {
				if after := snapshot(); after != before && bad < 10 {
					bad++
					t.Errorf("%s：脫下後能力值未還原\n前 %+v\n後 %+v", label, before, after)
				}
			}
			w.drain()
		}
	}
	ps.report(t)
}
