package system

// 怪物的細節：換目標、隔牆、群體重生、定時出現。

import (
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// 地圖 4 上隔著一格牆的兩個位置：wallX 右邊一格是牆，再過去又是平地。
const wallX, wallY int32 = 33159, 32700

// yamlFile 把內容寫到暫存檔，回傳路徑。
func yamlFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "table.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMonsterTurnsToNextHated(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	mob := w.npc(t, 45008, p.X+2, p.Y)
	const gone, left uint64 = 98, 99 // 已經離線的人
	mob.AggroTarget = gone
	mob.HateList = map[uint64]int32{gone: 100, left: 50, p.SessionID: 10}
	w.npcAI.tickMonsterAI(mob)
	w.drain()
	if mob.AggroTarget != p.SessionID || len(mob.HateList) != 1 {
		t.Errorf("要改打還在的人 %d %v", mob.AggroTarget, mob.HateList)
	}
	// 沒惹過牠的 GM 不追
	p.AccessLevel, mob.HateList = 200, nil
	if w.npcAI.npcCanKeepTargetLikeJava(mob, p) {
		t.Error("GM 沒打牠就不該追")
	}
}

// 群體一起反擊，但只限同一個副本裡的隊員。
func TestGroupHateStaysInInstance(t *testing.T) {
	w := newFullWorld(t)
	leader, near, far := w.npc(t, 45008, sweepX, sweepY), w.npc(t, 45008, sweepX+1, sweepY), w.npc(t, 45008, sweepX+2, sweepY)
	far.ShowID = 7
	leader.GroupInfo = &world.MobGroupInfo{Leader: leader, Members: []*world.NpcInfo{leader, near, far}}
	linkMobGroupHateLikeJava(leader, 1)
	if near.AggroTarget != 1 || far.AggroTarget != 0 {
		t.Errorf("同副本=%d 別的副本=%d", near.AggroTarget, far.AggroTarget)
	}
}

func TestDuplicateAndRemovedMonstersAreSkipped(t *testing.T) {
	w := newFullWorld(t)
	old := w.npc(t, 45008, sweepX, sweepY)
	fresh := w.npc(t, 45008, sweepX+1, sweepY)
	fresh.ID = old.ID
	w.deps.World.AddNpc(fresh) // 同一個編號換了主人，舊的就當作已經移走
	old.PoisonDmgAmt, old.PoisonDmgTimer = 5, 1
	hp := old.HP
	w.npcAI.Update(0)
	if old.HP != hp {
		t.Error("已經移走的怪不該再行動")
	}
}

func TestMobSkillsNeedSightAndSpeech(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.place(p, wallX+2, wallY)
	mob := w.npc(t, 45008, wallX, wallY)
	mob.HateList = map[uint64]int32{p.SessionID: 1}
	const energyBolt = 4
	if w.npcAI.executeNpcSkill(mob, p, energyBolt, 0, 0, 0) {
		t.Error("牆後面打不到")
	}
	if got := w.npcAI.npcRandomMobSkillTargetLikeJava(mob, nil, -10); got != nil {
		t.Error("隨機目標不選牆後面的人")
	}
	if got := w.npcAI.npcRandomMobSkillTargetLikeJava(mob, nil, -1); got != nil {
		t.Error("隨機目標不選太遠的人")
	}
	mob.Heading = 2 // 面向右邊
	if got := w.npcAI.npcPhysicalSkillAreaTargetsLikeJava(mob, 3, 3); len(got) != 0 {
		t.Error("範圍攻擊打不到牆後面的人")
	}
	const poly = 3889
	if w.npcAI.executeNpcPolyLikeJava(mob, poly, 0) {
		t.Error("牆後面的人不會被變身")
	}

	// 站到旁邊就看得到了
	w.place(p, wallX-1, wallY)
	mob.AddDebuff(64, 100)
	if w.npcAI.executeNpcSkill(mob, p, energyBolt, 0, 0, 0) || mob.HasDebuff(64) {
		t.Error("沉默會讓這一次施法失敗，然後解除")
	}
	ring := give(t, w.deps, p, 20281, 1) // 變形控制戒指
	ring.Equipped = true
	p.Equip.Set(world.SlotRing1, ring)
	w.drain()
	if !w.npcAI.executeNpcPolyLikeJava(mob, poly, 0) || !p.PendingPolySkill || p.PolyID != 0 {
		t.Error("戴變形控制戒指的人自己選要變成什麼")
	}
	w.drain()
}

// 被逼到牆邊時往旁邊逃。
func TestMonsterFleesAroundWalls(t *testing.T) {
	w := newFullWorld(t)
	mob := w.npc(t, 45008, wallX, wallY)
	npcFleeFrom(w.deps.World, mob, wallX-1, wallY, w.deps.MapData)
	if mob.X == wallX+1 && mob.Y == wallY {
		t.Error("不能走進牆裡")
	}
}

func TestGuardLosesFarAndHiddenCriminals(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.place(p, wallX+2, wallY)
	guard := w.npc(t, 45008, wallX, wallY)
	guard.Ranged, guard.AggroTarget = 8, p.SessionID
	hp := p.HP
	w.npcAI.tickGuardAI(guard)
	if p.HP != hp || guard.MoveTimer == 0 {
		t.Errorf("隔牆射不到，要走過去（HP %d 移動 %d）", p.HP, guard.MoveTimer)
	}
	w.place(p, wallX+60, wallY)
	w.npcAI.tickGuardAI(guard)
	if guard.AggroTarget != 0 {
		t.Error("超過 30 格就不追了")
	}
	w.drain()
}

// 地上的東西被別人先撿走，原本不會撿東西的怪就不再找下一個。
func TestNonLooterForgetsMissingItem(t *testing.T) {
	w := newFullWorld(t)
	mob := w.npc(t, 45008, sweepX, sweepY)
	mob.PickupID, mob.Behavior.PicksUpItems = 999, false
	if w.npcAI.npcPickupTarget(mob) != nil || mob.PickupID != 0 {
		t.Error("要放棄")
	}
}

// 同族的同伴都很健康時，補血類的技能先不用。
func TestCompanionHealWaitsUntilHurt(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	mob, friend := w.npc(t, 45008, p.X+2, p.Y), w.npc(t, 45008, p.X+3, p.Y)
	mob.Family, friend.Family = "同族", "同族"
	mob.AggroTarget, mob.HateList = p.SessionID, map[uint64]int32{p.SessionID: 1}
	var err error
	w.deps.MobSkills, err = data.LoadMobSkillTable(yamlFile(t, `mob_skills:
  - mob_id: 45008
    skills:
      - { act_no: 0, type: 2, trigger_random: 100, trigger_companion_hp: 50, trigger_range: -14, skill_id: 1, change_target: 2 }
`))
	if err != nil {
		t.Fatal(err)
	}
	mob.HP = 1
	w.npcAI.tickMonsterAI(mob)
	if mob.HP != 1 {
		t.Error("同伴沒受傷就不該補血")
	}
	w.drain()
}

// 被打時說的話一輩子只說一次，重生後才會再說。
func TestUnderAttackChatOnce(t *testing.T) {
	w := newFullWorld(t)
	chats, err := data.LoadNpcChatTable(yamlFile(t, "chats:\n  - { npc_id: 45008, chat_timing: 4, chat_id1: \"$994\", start_delay_time: 1000 }\n"))
	if err != nil {
		t.Fatal(err)
	}
	mob := w.npc(t, 45008, sweepX, sweepY)
	StartNpcChat(mob, data.ChatTimingUnderAttack, chats)
	if !mob.ChatActive {
		t.Fatal("第一次被打要說話")
	}
	StopNpcChat(mob)
	StartNpcChat(mob, data.ChatTimingUnderAttack, chats)
	if mob.ChatActive {
		t.Error("只說一次")
	}
}

// 隊長重生時舊隊員離開、新隊員跟著出來；同一圈也到時間的舊隊員不會再重生。
func TestMobGroupRespawnsTogether(t *testing.T) {
	w := newFullWorld(t)
	groups, err := data.LoadMobGroupTable(yamlFile(t, `mobgroups:
  - id: 1
    leader_id: 45008
    minions:
      - { npc_id: 45005, count: 2 }
      - { npc_id: 999999999, count: 1 }
`))
	if err != nil {
		t.Fatal(err)
	}
	w.deps.MobGroups = groups
	s := NewNpcRespawnSystem(w.deps.World, w.deps.MapData, w.deps)
	leader, minion := w.npc(t, 45008, sweepX, sweepY), w.npc(t, 45005, sweepX+1, sweepY)
	leader.MobGroupID, leader.SpawnMapID, leader.SpawnX, leader.SpawnY = 1, sweepMap, sweepX, sweepY
	minion.IsMinion = true
	leader.GroupInfo = &world.MobGroupInfo{Leader: leader, Members: []*world.NpcInfo{leader, minion}}
	leader.Dead, leader.RespawnTimer = true, 1
	minion.Dead, minion.DeleteTimer = true, 1
	s.Update(0)
	if leader.Dead {
		t.Fatal("隊長要重生")
	}
	if n := len(leader.GroupInfo.Members); n != 3 {
		t.Errorf("隊長加兩個隊員，實際 %d", n)
	}
	if w.deps.World.GetNpc(minion.ID) != nil {
		t.Error("舊隊員要離開")
	}
	w.drain()
}

// 整個範圍只有一格空著、又不能走：抽籤沒抽到也要逐格找出來。
func TestSpawnSweepsAreaForLastFreeTile(t *testing.T) {
	ws := world.NewState()
	const size = 60
	free := [2]int32{120, 140}
	id := int32(200_000_001)
	for x := int32(100); x < 100+size; x++ {
		for y := int32(100); y < 100+size; y++ {
			if [2]int32{x, y} != free {
				ws.AddNpc(&world.NpcInfo{ID: id, X: x, Y: y, MapID: 1})
				id++
			}
		}
	}
	x, y, ok := FindNpcSpawnPoint(NpcSpawnRule{MapID: 1, LocX1: 100, LocY1: 100, LocX2: 100 + size, LocY2: 100 + size},
		ws, fakeSpawnMap{}, 0, rand.New(rand.NewSource(1)))
	if !ok || x != free[0] || y != free[1] {
		t.Errorf("(%d,%d) %v", x, y, ok)
	}
}

func TestTimeSpawnComesAndGoes(t *testing.T) {
	w := newFullWorld(t)
	spawns, err := data.LoadTimeSpawns(yamlFile(t, `spawns:
  - { npc_id: 45005, map_id: 4, x: 33442, y: 32797, count: 2, start: "06:00", end: "18:00" }
`))
	if err != nil {
		t.Fatal(err)
	}
	s := NewTimeSpawnSystem(w.deps.World, w.deps.MapData, w.deps, spawns)
	minute := 12 * 60
	s.minute = func() int { return minute }
	s.Update(0)
	s.Update(0) // 時段內不會重複出現
	list := w.deps.World.NpcList()
	if len(list) != 2 {
		t.Fatalf("時段開始要出現 2 隻，實際 %d", len(list))
	}
	w.deps.World.RemoveNpc(list[0].ID) // 其中一隻已經被別的系統移走
	minute = 20 * 60
	s.Update(0)
	if n := len(w.deps.World.NpcList()); n != 0 {
		t.Errorf("時段結束後還有 %d 隻", n)
	}
}

// 周圍完全沒有空位時，隊員與定時出現的怪都先不出來。
func TestNoRoomToSpawn(t *testing.T) {
	w := newFullWorld(t)
	leader := w.npc(t, 45008, sweepX, sweepY)
	for x := sweepX - 12; x <= sweepX+12; x++ {
		for y := sweepY - 12; y <= sweepY+12; y++ {
			if x != sweepX || y != sweepY {
				w.npc(t, 45005, x, y)
			}
		}
	}
	before := len(w.deps.World.NpcList())
	groups, err := data.LoadMobGroupTable(yamlFile(t, "mobgroups:\n  - { id: 1, leader_id: 45008, minions: [{ npc_id: 45005, count: 1 }] }\n"))
	if err != nil {
		t.Fatal(err)
	}
	NewNpcRespawnSystem(w.deps.World, w.deps.MapData, w.deps).respawnMobGroup(leader, groups.Get(1))
	NewTimeSpawnSystem(w.deps.World, w.deps.MapData, w.deps, []data.TimeSpawn{{NpcID: 45005, MapID: sweepMap, X: sweepX, Y: sweepY, Count: 1}}).spawn(0)
	if n := len(w.deps.World.NpcList()); n != before {
		t.Errorf("多了 %d 隻", n-before)
	}
}
