package handler_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// npcActions 取出處理層原始碼中所有 case "..." 的動作字串。
func npcActions(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`case "([^"\n]*)"|== "([a-zA-Z0-9 _-]+)"`)
	seen := map[string]bool{"": true}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			seen[m[1]+m[2]] = true
		}
	}
	var out []string
	for a := range seen {
		out = append(out, a)
	}
	slices.Sort(out)
	return out
}

// specialNpcs 取出處理層原始碼與 NPC 服務設定中點名的 NPC 編號。
func specialNpcs(t *testing.T) map[int32]bool {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, "../../data/yaml/npc_services.yaml")
	re := regexp.MustCompile(`\b[5-9]\d{4}\b`)
	ids := map[int32]bool{}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllString(string(src), -1) {
			n, err := strconv.Atoi(m)
			if err != nil {
				t.Fatal(err)
			}
			ids[int32(n)] = true
		}
	}
	return ids
}

// TestEveryNpcTalkAndAction 對每個非怪物 NPC 點擊對話；被點名的 NPC 與每種類型的第一個
// 另外送出每一種動作字串。確認不會 panic。
func TestEveryNpcTalkAndAction(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.X, p.Y = 33000, 33000
	base := *p
	actions := npcActions(t)
	special, implSeen := specialNpcs(t), map[string]bool{}

	var panics []string
	seen := map[string]bool{}
	try := func(label string, f func()) {
		defer func() {
			if r := recover(); r != nil {
				where := panicSite(string(debug.Stack()))
				if !seen[where] {
					seen[where] = true
					panics = append(panics, fmt.Sprintf("%s: %v @ %s", label, r, where))
				}
			}
		}()
		f()
	}

	const objID = int32(5000)
	npcs, full := 0, 0
	for id := int32(1); id < 200000; id++ {
		tmpl := deps.Npcs.Get(id)
		if tmpl == nil || tmpl.Impl == "L1Monster" {
			continue
		}
		npcs++
		npc := &world.NpcInfo{ID: objID, NpcID: id, Impl: tmpl.Impl, Name: tmpl.Name, Level: tmpl.Level, MapID: 4, X: 33000, Y: 33001}
		deps.World.AddNpc(npc)
		*p = base
		p.Inv, p.Known = world.NewInventory(), world.NewKnownEntities()
		p.Level, p.HP, p.MaxHP, p.MP, p.MaxMP = 52, 50, 500, 20, 500
		p.ClassType = int16(npcs % 7)
		give(t, deps, p, world.AdenaItemID, 100000)

		try(fmt.Sprintf("對話 NPC %d %s", id, tmpl.Name), func() {
			handler.HandleNpcTalk(sess, request(objID), deps)
		})
		var send []string
		if special[id] || !implSeen[tmpl.Impl] {
			send, implSeen[tmpl.Impl] = actions, true
			full++
		}
		for _, a := range send {
			try(fmt.Sprintf("NPC %d %s 動作 %q", id, tmpl.Name, a), func() {
				handler.HandleNpcAction(sess, request(objID, a), deps)
			})
		}
		drain(sess)
		deps.World.RemoveNpc(objID)
	}
	t.Logf("對話 %d 個 NPC，其中 %d 個再測 %d 種動作", npcs, full, len(actions))
	for _, p := range panics {
		t.Error(p)
	}
}
