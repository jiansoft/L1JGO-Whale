package system

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/l1jgo/server/internal/data"
)

// 副本裡帶隊員的隊長：隊員跟著出生、編進同一群、算進這一輪的怪物數；不存在的隊員略過。
func TestQuestWorldSpawnsGroupMinions(t *testing.T) {
	yaml := `
dungeons:
  - id: 804
    name: "隊伍副本"
    map_id: 999
    time_limit: -1
    rounds:
      - id: -1
        spawns:
          - { npc_id: 99001, count: 1, fixed: [100, 100], group_id: 7 }
`
	sys, ws, deps := newQuestWorldSpawnTestSystem(t, yaml)
	path := filepath.Join(t.TempDir(), "mobgroup.yaml")
	if err := os.WriteFile(path, []byte(`
mobgroups:
  - id: 7
    leader_id: 99001
    remove_group_if_leader_die: true
    minions:
      - {npc_id: 99001, count: 3}
      - {npc_id: 0, count: 2}
      - {npc_id: 99001, count: 0}
      - {npc_id: 12345678, count: 1}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	groups, err := data.LoadMobGroupTable(path)
	if err != nil {
		t.Fatal(err)
	}
	deps.MobGroups = groups

	p := newQuestWorldTestPlayer(1001, 50, 50, 4)
	ws.AddPlayer(p)
	inst := sys.Enter(p, 804)
	if inst == nil {
		t.Fatal("Enter 失敗")
	}
	if got := inst.NpcCount(); got != 4 {
		t.Fatalf("隊長加 3 名隊員應有 4 隻，實際 %d", got)
	}
	var leader int
	for _, npc := range ws.NpcList() {
		if npc.GroupInfo == nil || npc.GroupInfo.Leader == nil || !npc.GroupInfo.RemoveGroupOnDeath {
			t.Fatalf("NPC %d 應編入群組", npc.ID)
		}
		if npc.GroupInfo.Leader == npc {
			leader++
		} else if !npc.IsMinion {
			t.Fatal("隊員應標記為 minion")
		}
	}
	if leader != 1 || len(ws.NpcList()[0].GroupInfo.Members) != 4 {
		t.Fatalf("隊長數=%d", leader)
	}
	if sys.spawnGroupMinions(inst, nil, nil) != 0 {
		t.Fatal("沒有隊長不應出生隊員")
	}
}

// 野外重生的群體：打隊員時隊長也會一起反擊；隊員死了要從群組移除。
func TestRespawnedGroupSharesHate(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	group := w.deps.MobGroups.Get(2)
	if group == nil {
		t.Skip("沒有群組 2")
	}
	leader := w.npc(t, group.LeaderID, p.X+3, p.Y)
	s := NewNpcRespawnSystem(w.deps.World, w.deps.MapData, w.deps)
	s.respawnMobGroup(leader, group)
	w.drain()
	members := leader.GroupInfo.Members
	if len(members) < 2 {
		t.Fatalf("群組只有 %d 隻", len(members))
	}
	minion := members[1]
	if minion.GroupInfo != leader.GroupInfo {
		t.Fatal("隊員應回指同一個群組")
	}

	AddHate(minion, p.SessionID, 10)
	if leader.AggroTarget != p.SessionID {
		t.Fatal("打隊員時隊長應一起反擊")
	}

	handleMobGroupDeath(minion)
	for _, m := range leader.GroupInfo.Members {
		if m == minion {
			t.Fatal("死掉的隊員應從群組移除")
		}
	}
}

// 已經在副本裡的玩家進入新副本時，先安靜地離開原本那個，原副本沒人了就結束。
func TestQuestWorldReenterLeavesPreviousInstance(t *testing.T) {
	yaml := `
dungeons:
  - id: 805
    name: "重進副本"
    map_id: 999
    time_limit: -1
    rounds:
      - id: -1
        spawns:
          - { npc_id: 99001, count: 1, fixed: [100, 100] }
`
	sys, ws, _ := newQuestWorldSpawnTestSystem(t, yaml)
	p := newQuestWorldTestPlayer(1001, 50, 50, 4)
	ws.AddPlayer(p)
	first := sys.Enter(p, 805)
	second := sys.Enter(p, 805)
	if first == nil || second == nil || first.ID == second.ID || p.ShowID != second.ID {
		t.Fatalf("應進入新副本：%v %v show=%d", first, second, p.ShowID)
	}
	if got := len(ws.NpcList()); got != 1 {
		t.Fatalf("舊副本的怪應清掉，世界上剩 %d 隻", got)
	}
	p.ShowID = 424242 // 指向不存在的副本時只清旗標
	sys.silentExit(p)
	if p.ShowID != 0 {
		t.Fatal("不存在的副本應清掉 ShowID")
	}
}
