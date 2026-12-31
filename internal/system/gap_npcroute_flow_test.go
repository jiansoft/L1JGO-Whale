package system

// 以真實 YAML 資料按下每個 NPC 的傳送、升級、製作與比賽按鈕；YAML 對話的各種分支。

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/dialog"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
	"gopkg.in/yaml.v3"
)

func TestEveryNpcButtonKeepsInventoryValid(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	homeX, homeY := p.X, p.Y

	var actions []string
	for c := 'a'; c <= 'z'; c++ {
		actions = append(actions, string(c), string(c-32))
	}
	for i := range 60 {
		actions = append(actions, fmt.Sprintf("a%d", i), fmt.Sprintf("craft%d", i), fmt.Sprintf("request craft%d", i))
	}
	actions = append(actions, "request firecrystal", "teleportURL", "teleportURLA", "buy", "sell", "0")

	for npcID := int32(40000); npcID < 100000; npcID++ {
		if w.deps.Npcs.Get(npcID) == nil {
			continue
		}
		var used []string
		for _, a := range actions {
			recipe := w.deps.ItemMaking.GetByNpcAction(npcID, a)
			if w.deps.Teleports.Get(npcID, a) != nil || w.deps.ItemUpgrades.Get(npcID, a) != nil || recipe != nil {
				used = append(used, a)
			}
		}
		if len(used) == 0 {
			continue
		}
		npc := w.npc(t, npcID, homeX+1, homeY)
		for _, a := range used {
			resetPlayer(p, 1)
			p.Level, p.HP, p.MP = 99, p.MaxHP, p.MaxMP
			p.X, p.Y, p.MapID = homeX, homeY, npc.MapID
			p.Inv = world.NewInventory()
			p.Equip = world.Equipment{}
			give(t, w.deps, p, world.AdenaItemID, 10_000_000)
			recipe := w.deps.ItemMaking.GetByNpcAction(npcID, a)
			if recipe != nil {
				for _, m := range recipe.Materials {
					item := give(t, w.deps, p, m.ItemID, max(m.Amount, 1))
					item.EnchantLvl = int8(m.EnchantLvl)
				}
			}
			if upg := w.deps.ItemUpgrades.Get(npcID, a); upg != nil {
				give(t, w.deps, p, upg.MainItemID, 1)
				for i, id := range upg.NeedItemIDs {
					if i < len(upg.NeedCounts) {
						give(t, w.deps, p, id, upg.NeedCounts[i])
					}
				}
			}
			handler.HandleNpcAction(p.Session, reqBytes(npc.ID, a), w.deps)
			if recipe != nil {
				handler.HandleCraftAmount(p.Session, reqBytes(npc.ID, int32(1), byte(0), a), p, w.deps)
			}
			checkInventory(t, fmt.Sprintf("NPC %d %s", npcID, a), p)
			w.drain()
		}
		w.deps.World.RemoveNpc(npc.ID)
		if t.Failed() {
			return
		}
	}
}

func TestYamlDialogBranches(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	npc := w.npc(t, 45005, p.X+1, p.Y)
	dir := filepath.Join(t.TempDir(), fmt.Sprintf("%d_test", npc.NpcID))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("_routes.yaml", `on_talk:
  - when: { level_lt: 10 }
    send: missing
  - when: { level_lt: 20 }
    send: broken
  - when: { level_lt: 30 }
    send: hello
    refresh: 1s
  - when: { level_lt: 40 }
    send: hello
    refresh: 1s
    duration: 5s
on_action:
  go:
    then_send: hello
  no:
    require:
      - { level_gte: 99 }
`)
	write("hello.htm", `{{.Name}}`)
	write("missing.htm", `x`)
	write("broken.htm", `{{.NoSuchField}}`)
	regs, err := dialog.LoadAll(filepath.Dir(dir))
	if err != nil {
		t.Fatal(err)
	}
	w.deps.Dialogs = dialog.NewManager()
	delete(regs[npc.NpcID].Dialogs, "missing") // 模擬熱重載後缺模板
	w.deps.Dialogs.SetAll(regs)
	handler.SetDialogManagerForLive(w.deps)

	talk := func(level int16) int {
		p.Level, p.LiveDialog = level, nil
		p.Session.FlushOutput()
		w.drain()
		if !handler.TryDispatchTalk(p.Session, p, npc.ID, w.deps) {
			return -1
		}
		p.Session.FlushOutput()
		return p.Session.OutQueue.Len()
	}
	if talk(5) != 0 || talk(15) != 0 {
		t.Fatal("缺模板或渲染失敗不可送出對話")
	}
	if talk(25) != 1 || p.LiveDialog == nil {
		t.Fatal("應啟用 live dialog")
	}
	if talk(35) != 1 || p.LiveDialog.ExpiresAt > time.Now().Unix()+6 {
		t.Fatal("應依設定的時限結束")
	}
	if talk(50) != -1 {
		t.Fatal("沒有符合的分支")
	}
	for _, action := range []string{"go", "no", "無"} {
		if got := handler.TryDispatchAction(p.Session, p, npc.ID, action, w.deps); got != (action != "無") {
			t.Fatalf("%s=%v", action, got)
		}
	}
	for _, id := range []int32{0, 999999} {
		if handler.TryDispatchTalk(p.Session, p, id, w.deps) || handler.TryDispatchAction(p.Session, p, id, "go", w.deps) {
			t.Fatal("不存在的 NPC")
		}
	}
}

// 每個傳送員按鈕：金幣足夠時傳到目的地，不足時原地不動；變身師的每個形態。
func TestEveryTeleporterAndPolyButton(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	raw, err := os.ReadFile("../../data/yaml/teleport_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Teleports []struct {
			NpcID  int32  `yaml:"npc_id"`
			Action string `yaml:"action"`
			Price  int32  `yaml:"price"`
		} `yaml:"teleports"`
	}
	if err := yaml.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	homeX, homeY := p.X, p.Y
	placed := map[int32]int32{}
	pressed, moved := 0, 0
	for _, tp := range list.Teleports {
		if w.deps.Npcs.Get(tp.NpcID) == nil {
			continue
		}
		objID, ok := placed[tp.NpcID]
		if !ok {
			npc := w.npc(t, tp.NpcID, homeX+1, homeY)
			objID = npc.ID
			placed[tp.NpcID] = objID
		}
		for _, rich := range []bool{false, true} {
			resetPlayer(p, 1)
			p.Level, p.HP, p.MP = 99, p.MaxHP, p.MaxMP
			p.X, p.Y, p.MapID = homeX, homeY, sweepMap
			p.ScrollTPTick = 0
			p.Inv = world.NewInventory()
			if rich {
				give(t, w.deps, p, world.AdenaItemID, 50_000_000)
			}
			handler.HandleNpcAction(p.Session, reqBytes(objID, tp.Action), w.deps)
			pressed++
			if p.ScrollTPTick > 0 {
				moved++
				if !rich && tp.Price > 0 {
					t.Fatalf("NPC %d「%s」沒付錢也被傳送了", tp.NpcID, tp.Action)
				}
			}
			checkInventory(t, tp.Action, p)
			w.drain()
		}
	}
	if pressed == 0 || moved == 0 {
		t.Fatalf("按了 %d 次，傳送了 %d 次", pressed, moved)
	}

	// 變身師：形態按鈕不限 NPC，付得起才變身
	rawSvc, err := os.ReadFile("../../data/yaml/npc_services.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var svc struct {
		Services struct {
			Polymorph struct {
				Forms []struct {
					Action string `yaml:"action"`
				} `yaml:"forms"`
			} `yaml:"polymorph"`
		} `yaml:"npc_services"`
	}
	if err := yaml.Unmarshal(rawSvc, &svc); err != nil {
		t.Fatal(err)
	}
	if len(svc.Services.Polymorph.Forms) == 0 || len(placed) == 0 {
		t.Fatal("沒有變身形態或傳送員")
	}
	host := placed[firstKey(placed)]
	for _, f := range svc.Services.Polymorph.Forms {
		for _, rich := range []bool{false, true} {
			p.Inv, p.PolyID = world.NewInventory(), 0
			if rich {
				give(t, w.deps, p, world.AdenaItemID, 1_000_000)
			}
			handler.HandleNpcAction(p.Session, reqBytes(host, f.Action), w.deps)
			if !rich && p.PolyID != 0 {
				t.Fatalf("沒付錢不可變身：%s", f.Action)
			}
			w.drain()
		}
	}
}

func firstKey(m map[int32]int32) int32 {
	for k := range m {
		return k
	}
	return 0
}
