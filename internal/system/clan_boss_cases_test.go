package system

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 收人的條件不符或資料庫寫不進去時，誰的血盟都不會變。
func TestClanJoinRefusals(t *testing.T) {
	f := newClanFlow(t)
	king, sk := f.member(t, "大王", 0)
	prince, sp := f.member(t, "小王", 0)
	knight, _ := f.member(t, "騎士", 1)
	big := f.found(t, king, sk, "大國")

	f.s.JoinResponse(sk, king, prince.CharID, true)
	if prince.ClanID != 0 {
		t.Fatal("盟主沒完成 45 級試煉，不能收王族")
	}
	king.Cha = 0
	f.s.JoinResponse(sk, king, knight.CharID, true)
	if knight.ClanID != 0 {
		t.Fatal("人數已滿不能再收")
	}
	king.Cha = 10
	restore := failOn(t, f.db, "clan_members", "INSERT")
	f.s.JoinResponse(sk, king, knight.CharID, true)
	restore()
	if knight.ClanID != 0 || len(big.Members) != 1 {
		t.Fatal("寫入失敗不能加入")
	}

	// 附近的人掛著已經解散的血盟：當作沒看到
	knight.ClanID = 987654
	king.X += 500
	f.deps.World.UpdatePosition(king.SessionID, king.X, king.Y, king.MapID, 0)
	f.s.JoinRequest(sp, prince)
	if knight.PendingYesNoType != 0 {
		t.Fatal("血盟不存在的人不能收人")
	}
	knight.ClanID = 0

	// 小王自己的盟：身邊只有自己盟的幹部時不能申請聯合
	small := f.found(t, prince, sp, "小國")
	small.Members[knight.CharID] = &world.ClanMember{CharID: knight.CharID, CharName: knight.Name, Rank: world.ClanRankGuardian}
	knight.ClanID, knight.ClanRank = small.ClanID, world.ClanRankGuardian
	f.s.JoinRequest(sp, prince)
	if knight.PendingYesNoType != 0 {
		t.Fatal("已經是同一血盟")
	}

	king.SetQuestStep(questLevel45, 255)
	king.Cha = 0
	f.s.JoinResponse(sk, king, prince.CharID, true)
	if prince.ClanID != small.ClanID {
		t.Fatal("併盟後人數超過上限不能併")
	}
	king.Cha = 10
	prince.ClassType = 1
	f.s.JoinResponse(sk, king, prince.CharID, true)
	if prince.ClanID != small.ClanID {
		t.Fatal("只有王族能帶著血盟併進來")
	}
	prince.ClassType = 0
	restore = failOn(t, f.db, "clan_members", "UPDATE")
	f.s.JoinResponse(sk, king, prince.CharID, true)
	restore()
	if prince.ClanID != small.ClanID || f.deps.World.Clans.GetClan(small.ClanID) == nil {
		t.Fatal("寫入失敗不能併盟")
	}
}

// 驅逐離線的人：別盟的人不行，資料庫寫不進去時名單不變；盟徽顯示寫不進去時設定不變。
func TestClanOfflineBanAndEmblemFailures(t *testing.T) {
	f := newClanFlow(t)
	king, sk := f.member(t, "大王", 0)
	big := f.found(t, king, sk, "大國")
	stranger := offlineChar(t, f.deps, f.db, "路人")
	f.s.BanMember(sk, king, stranger.Name)

	mate := offlineChar(t, f.deps, f.db, "盟員")
	if err := f.deps.ClanRepo.AddMember(t.Context(), big.ClanID, big.ClanName, mate.ID, mate.Name, world.ClanRankPublic); err != nil {
		t.Fatal(err)
	}
	f.deps.World.Clans.AddMember(big.ClanID, &world.ClanMember{CharID: mate.ID, CharName: mate.Name, Rank: world.ClanRankPublic})
	restore := failOn(t, f.db, "clan_members", "DELETE")
	f.s.BanMember(sk, king, mate.Name)
	restore()
	if len(big.Members) != 2 {
		t.Fatal("寫入失敗時人還在盟裡")
	}
	f.s.BanMember(sk, king, mate.Name)
	if len(big.Members) != 1 {
		t.Fatal("離線的盟員應被驅逐")
	}

	before := big.EmblemStatus
	restore = failOn(t, f.db, "clans", "UPDATE")
	f.s.SetEmblemVisible(king, before == 0)
	restore()
	if big.EmblemStatus != before {
		t.Fatal("寫入失敗時盟徽顯示不變")
	}
}

// bossFixture 用暫存的設定檔建立首領出生系統；npcs 是現成的樣板。
func bossFixture(t *testing.T, w *fullWorld, spawns, groups string) *BossSpawnSystem {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	table, err := data.LoadBossSpawnTable(write("boss.yaml", spawns), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	d := *w.deps
	if d.MobGroups, err = data.LoadMobGroupTable(write("groups.yaml", groups)); err != nil {
		t.Fatal(err)
	}
	return NewBossSpawnSystem(d.World, d.MapData, &d, table)
}

// 出現機率 0、數量 0、沒有樣板的首領不排程；啟動時不出現的首領排在下一輪。
func TestBossSpawnSkipsUnusableEntries(t *testing.T) {
	w := newFullWorld(t)
	s := bossFixture(t, w, `
init_spawn: false
cycles:
  test: {period: 1h, end: 1m}
spawns:
  - {npc_id: 45008, cycle: test, map_id: 4, x: 33442, y: 32797, count: 0, percentage: 100}
  - {npc_id: 45008, cycle: test, map_id: 4, x: 33442, y: 32797, count: 1, percentage: 0}
  - {npc_id: 99999999, cycle: test, map_id: 4, x: 33442, y: 32797, count: 1, percentage: 100}
  - {npc_id: 45008, cycle: test, map_id: 4, x: 33442, y: 32797, count: 1, percentage: 100}
`, "mobgroups: []\n")
	if s.Count() != 1 {
		t.Fatalf("只有一筆能用：%d", s.Count())
	}
	if !s.slots[0].at.After(time.Now()) {
		t.Fatal("啟動時不出現，要等下一輪")
	}

	// 機率 1%：幾乎每次都要往後找好幾輪才輪到
	slot := s.slots[0]
	slot.spawn.Percentage = 1
	later := false
	for range 50 {
		slot.schedule(10)
		later = later || slot.round > 10
	}
	if !later {
		t.Fatal("沒抽中的那一輪要跳過")
	}
}

// 首領帶著隨從出現，附近的玩家看得到；下一輪之前把沒死的隨從清掉。
func TestBossSpawnWithMinions(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	s := bossFixture(t, w, `
init_spawn: true
cycles:
  test: {period: 1h, end: 1m}
spawns:
  - {npc_id: 45008, cycle: test, map_id: 4, map_random: 1, x: 33442, y: 32790, count: 1, percentage: 100, respawn_screen: true, group_id: 7}
`, "mobgroups:\n  - {id: 7, leader_id: 45008, minions: [{npc_id: 45008, count: 2}, {npc_id: 99999999, count: 1}]}\n")
	slot := s.slots[0]
	now := slot.at
	s.now = func() time.Time { return now }
	w.drain()
	s.Update(0)
	if len(slot.members) != 3 || len(slot.alive) != 1 {
		t.Fatalf("首領 %d、全部 %d", len(slot.alive), len(slot.members))
	}
	if len(drainSkillTestPackets(p.Session)) < 3 {
		t.Fatal("附近的玩家要看到首領和隨從")
	}
	s.Update(0) // 還活著就不會再出
	if len(slot.members) != 3 {
		t.Fatal("首領活著時不能再出一批")
	}

	boss, first, second := slot.alive[0], slot.members[1], slot.members[2]
	boss.Dead = true
	w.deps.World.RemoveNpc(first.ID)
	s.Update(0)
	now = slot.at
	s.Update(0)
	if w.deps.World.GetNpc(second.ID) != nil || slot.alive[0] == boss {
		t.Fatal("新的一輪要先清掉上一輪的隨從")
	}

	// 隨從找不到空位就不出
	spot := NpcSpawnRule{X: 33442, Y: 32790}
	leader := w.npc(t, 45008, spot.X, spot.Y)
	leader.MobGroupID = 7
	for x := spot.X - 12; x <= spot.X+12; x++ {
		for y := spot.Y - 12; y <= spot.Y+12; y++ {
			if !w.deps.World.IsOccupied(x, y, sweepMap, 0) {
				w.npc(t, 45008, x, y)
			}
		}
	}
	if got := s.spawnGroup(leader); len(got) != 0 {
		t.Fatalf("沒有空位不該有隨從：%d", len(got))
	}
}

// map_random 大於 1 時在連續的幾張圖裡挑一張。
func TestBossSpawnRandomMap(t *testing.T) {
	ws := world.NewState()
	s, now := newTestBossSystem(t, ws, true)
	s.deps = &handler.Deps{Npcs: s.deps.Npcs, Log: zap.NewNop()}
	slot := s.slots[0]
	slot.spawn.MapRandom = 3
	seen := map[int16]bool{}
	for range 100 {
		s.clear(slot)
		s.spawn(slot, *now)
		seen[slot.members[0].MapID] = true
		slot.alive = nil
	}
	if len(seen) != 3 || !seen[4] || !seen[5] || !seen[6] {
		t.Fatalf("應在 4～6 三張圖裡挑：%v", seen)
	}
}
