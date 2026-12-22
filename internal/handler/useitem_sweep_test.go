package handler_test

import (
	"fmt"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/data/datatest"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/system"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// newItemDeps 依 main.go 的方式接上道具使用會用到的資料表與系統。
func newItemDeps(t *testing.T) *handler.Deps {
	t.Helper()
	const dir = "../../data/yaml/"
	deps := newFlowDeps(t)
	engine := scripting.NewEngine(zap.NewNop())
	deps.Scripting = engine
	deps.Skills = must[*data.SkillTable](t)(datatest.Skills())
	deps.Npcs = must[*data.NpcTable](t)(datatest.Npcs())
	deps.Polys = must[*data.PolymorphTable](t)(datatest.Polymorphs())
	deps.SprTable = must[*data.SprTable](t)(datatest.Sprs())
	deps.ArmorSets = must[*data.ArmorSetTable](t)(data.LoadArmorSetTable(dir + "armor_set_list.yaml"))
	deps.ItemPowers = must[*data.ItemPowerTable](t)(data.LoadItemPowerTable(dir + "item_power.yaml"))
	deps.Resolvents = must[*data.ResolventTable](t)(data.LoadResolventTable(dir + "resolvent_list.yaml"))
	deps.SpellbookReqs = must[*data.SpellbookReqTable](t)(data.LoadSpellbookReqTable(dir + "spellbook_level_req.yaml"))
	deps.Dolls = must[*data.DollTable](t)(data.LoadDollTable(dir + "dolls.yaml"))
	deps.ItemBoxes = must[*data.ItemBoxTable](t)(data.LoadItemBoxTable(dir + "item_box.yaml"))
	deps.TreasureBoxes = must[*data.TreasureBoxTable](t)(data.LoadTreasureBoxTable(dir + "treasure_box.yaml"))
	deps.ItemVIPs = must[*data.ItemVIPTable](t)(data.LoadItemVIPTable(dir + "item_vip.yaml"))

	deps.NpcScripts = must[*data.NpcScriptTable](t)(data.LoadNpcScriptTable(dir + "item_scripts.yaml"))
	deps.NpcScript = system.NewNpcScriptSystem(deps)

	deps.ItemCreate = system.NewItemCreateSystem(deps)
	deps.ItemUse = system.NewItemUseSystem(deps)
	deps.Equip = system.NewEquipSystem(deps)
	deps.Skill = system.NewSkillSystem(deps)
	deps.Polymorph = system.NewPolymorphSystem(deps)
	deps.DollMgr = system.NewDollSystem(deps)
	deps.ItemGround = system.NewItemGroundSystem(deps)
	return deps
}

// TestUseEveryItem 讓每個道具各被「使用」一次，確認不會 panic。
func TestUseEveryItem(t *testing.T) {
	deps := newItemDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	other, _ := newPlayer(t, deps, 2, "乙")
	p.X, p.Y = 33000, 33000
	base := *p

	var panics []string
	seen := map[string]bool{}
	used := 0
	for id := int32(1); id < 600000; id++ {
		info := deps.Items.Get(id)
		if info == nil {
			continue
		}
		// 每個道具都從乾淨的角色狀態開始，避免前一個道具的效果干擾
		*p = base
		p.Inv, p.Known = world.NewInventory(), world.NewKnownEntities()
		p.Level, p.HP, p.MaxHP, p.MP, p.MaxMP = 52, 50, 500, 20, 500
		p.Str, p.Dex, p.Con, p.Wis, p.Intel, p.Cha = 18, 18, 18, 18, 18, 18
		p.ClassType = int16(used % 7)
		item := give(t, deps, p, id, 2)
		if info.Category == data.CategoryEtcItem {
			give(t, deps, p, world.AdenaItemID, 100000)
		}
		used++
		func() {
			defer func() {
				if r := recover(); r != nil {
					// 同一個當機位置只記一次
					where := panicSite(string(debug.Stack()))
					if !seen[where] {
						seen[where] = true
						panics = append(panics, fmt.Sprintf("道具 %d %s: %v @ %s", id, info.Name, r, where))
					}
				}
			}()
			handler.HandleUseItem(sess, request(item.ObjectID, other.CharID, uint16(33001), uint16(33000), int32(0)), deps)
		}()
		drain(sess)
		for _, it := range p.Inv.Items {
			if it.Count <= 0 {
				t.Errorf("使用道具 %d %s 後，背包留下數量 %d 的 %s", id, info.Name, it.Count, it.Name)
			}
		}
	}
	if used < 1000 {
		t.Fatalf("只跑了 %d 個道具", used)
	}
	t.Logf("使用了 %d 個道具", used)
	for _, p := range panics {
		t.Error(p)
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
