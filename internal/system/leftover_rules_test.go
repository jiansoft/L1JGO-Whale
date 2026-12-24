package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 每座城堡開機時都有一座守護塔在原位；妖魔城的戰區從 y 32250 開始。
func TestEveryCastleStartsWithTower(t *testing.T) {
	castles, err := data.LoadCastleTable("../../data/yaml/castles.yaml")
	if err != nil {
		t.Fatal(err)
	}
	spawns, err := data.LoadSpawnList("../../data/yaml/spawn_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range castles.All() {
		n := 0
		for _, s := range spawns {
			if (s.NpcID == guardianTower || s.NpcID == adenMainTower) && s.MapID == c.Tower.Map && s.X == c.Tower.X && s.Y == c.Tower.Y {
				n += s.Count
			}
		}
		if n != 1 {
			t.Errorf("%s 開機時有 %d 座塔", c.Name, n)
		}
	}
	if castles.CheckInWarArea(2, 32800, 32249, 4) || !castles.CheckInWarArea(2, 32800, 32250, 4) {
		t.Error("妖魔城戰區的北界不對")
	}
}

// 變身中的盟主不能占領城堡，恢復原形後可以。
func TestPolymorphedLeaderCannotTakeCastle(t *testing.T) {
	s := newSiege(t)
	s.info.IsWar, s.info.OwnerClanID = true, 0
	pt := s.deps.Castles.Get(1).Tower
	crown := s.npc(t, 81125, pt.X, pt.Y)
	s.attacker.ClassType, s.attacker.ClanID, s.red.LeaderID, s.red.HasCastle = 0, s.red.ClanID, s.attacker.CharID, 0
	s.deps.World.UpdatePosition(s.attacker.SessionID, pt.X, pt.Y+1, pt.Map, 0)
	s.attacker.TempCharGfx = 95
	if s.castle.HandleCrownClick(s.attacker.Session, s.attacker, crown); s.info.OwnerClanID != 0 {
		t.Fatal("變身中不能占領")
	}
	s.attacker.TempCharGfx = 0
	if s.castle.HandleCrownClick(s.attacker.Session, s.attacker, crown); s.info.OwnerClanID != s.red.ClanID {
		t.Fatal("恢復原形後應該能占領")
	}
}

// 拿狂戰士斧或牛人斧頭的人多受一半的傷。
func TestBerserkerAxesHurtMore(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for weapon, want := range map[int32]int32{1: 100, itemBerserkerAxe: 150, itemMinotaurAxe: 150} {
		p.Equip.Set(world.SlotWeapon, &world.InvItem{ItemID: weapon})
		p.HP = 500
		if hurtPlayer(w.deps, p, 100); 500-p.HP != want {
			t.Errorf("武器 %d：受傷 %d，應為 %d", weapon, 500-p.HP, want)
		}
	}
}

// 所有扣魔的路徑都要算智力與頭盔的減免。
func TestEverySpellPaysReducedMP(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for _, id := range []int32{51, 58, 69, 118} { // 召喚術、火牢、集體傳送術、援護盟友
		skill := w.deps.Skills.Get(id)
		if skill == nil {
			t.Fatalf("沒有技能 %d", id)
		}
		p.Intel, p.InitBonus.MPSaving, p.MP = 18, 1, 500
		want := int32(adjustedSkillMPConsume(p, skill))
		if want >= int32(skill.MpConsume) || int(want) != w.skill.MPCost(p, skill) {
			t.Fatalf("技能 %d 應該有減免：%d / %d", id, want, skill.MpConsume)
		}
		if w.skill.ConsumeSkillResources(p.Session, p, skill); 500-p.MP != want {
			t.Errorf("技能 %d 扣了 %d，應為 %d", id, 500-p.MP, want)
		}
	}
	skill := w.deps.Skills.Get(69)
	p.MP = 500
	w.skill.executeTeleportSpell(p.Session, p, skill, 0)
	if want := int32(adjustedSkillMPConsume(p, skill)); 500-p.MP != want {
		t.Errorf("集體傳送術扣了 %d，應為 %d", 500-p.MP, want)
	}
}

// 穿著巨蟻女皇的金翅膀，負重太高時照樣回血；回魔沒有這個效果。
func TestGoldenWingsIgnoreWeightForHP(t *testing.T) {
	w := newFullWorld(t)
	regen := NewRegenSystem(w.deps.World, w.deps.Scripting, nil, w.deps.Config)
	p := w.player(t, 1, "甲")
	p.Food = 100
	p.Inv.AddItem(40308, 1, "鉛塊", 0, 100000000, false, 0)
	run := func() (hp, mp int32) {
		p.HP, p.MP, p.RegenHPAcc = 500, 500, 1000
		regen.tickHPRegen(p)
		regen.tickMPRegen(p)
		w.drain()
		return p.HP - 500, p.MP - 500
	}
	if hp, mp := run(); hp != 0 || mp != 0 {
		t.Fatalf("超重不該回復：%d %d", hp, mp)
	}
	give(t, w.deps, p, itemGoldenWings, 1).Equipped = true
	if hp, mp := run(); hp <= 0 || mp != 0 {
		t.Errorf("穿著金翅膀：回了 %d HP、%d MP", hp, mp)
	}
}

// 怪物隊員閒置時跟著隊長：離開 2 格以上才靠過去；隊長自己與沒有隊伍的怪物照常閒逛。
func TestMinionsFollowLeader(t *testing.T) {
	w := newFullWorld(t)
	leader, minion := w.npc(t, 45005, 33100, 32700), w.npc(t, 45005, 33108, 32700)
	if w.npcAI.followLeader(minion) {
		t.Fatal("沒有隊伍不該跟")
	}
	info := &world.MobGroupInfo{Leader: leader, Members: []*world.NpcInfo{leader, minion}}
	leader.GroupInfo, minion.GroupInfo = info, info
	if w.npcAI.followLeader(leader) {
		t.Fatal("隊長不跟別人")
	}
	for range 30 {
		if !w.npcAI.followLeader(minion) {
			t.Fatal("隊員應該跟著隊長")
		}
	}
	if d := chebyshev32(leader.X, leader.Y, minion.X, minion.Y); d != 2 {
		t.Errorf("隊員停在 %d 格外，應為 2", d)
	}
	leader.Dead = true
	if w.npcAI.followLeader(minion) {
		t.Error("隊長死了就不跟")
	}
}

// 頭目的活動範圍：19 個重生點走遠會傳回去，水之精靈站著不動；隨從跟頭目一樣。
func TestBossRoamLimits(t *testing.T) {
	w := newFullWorld(t)
	table, err := data.LoadBossSpawnTable("../../data/yaml/boss_spawn.yaml", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	limited, still := 0, 0
	for _, s := range table.Spawns {
		if s.RoamLimit == 100 {
			limited++
		}
		if s.StandStill {
			still++
			if s.NpcID != 45931 {
				t.Errorf("%d 不該站著不動", s.NpcID)
			}
		}
	}
	if limited != 19 || still != 1 {
		t.Fatalf("有活動範圍的 %d 個、站著不動的 %d 個", limited, still)
	}
	s := NewBossSpawnSystem(w.deps.World, w.deps.MapData, w.deps, table)
	for _, slot := range s.slots {
		if slot.spawn.NpcID != 45545 { // 黑長者帶隨從
			continue
		}
		s.spawn(slot, time.Now())
		if len(slot.members) < 2 {
			t.Fatal("黑長者應該帶隨從")
		}
		for _, npc := range slot.members {
			if npc.RoamLimit != 100 {
				t.Errorf("NPC %d 的活動範圍是 %d", npc.NpcID, npc.RoamLimit)
			}
		}
		return
	}
	t.Fatal("找不到黑長者")
}

// 副本：GM 傳喚的人與 GM 看得到彼此；訪客離開不會讓副本結束；成員離開副本地圖就退出副本。
func TestDungeonVisitorsAndLeaving(t *testing.T) {
	w := newFullWorld(t)
	table, err := data.LoadDungeonTable("../../data/yaml/quest_dungeons.yaml")
	if err != nil {
		t.Fatal(err)
	}
	quest := NewQuestWorldSystem(w.deps.World, table, w.deps)
	w.deps.QuestWorld = quest
	member, gm, guest := w.player(t, 1, "甲"), w.player(t, 2, "管理員"), w.player(t, 3, "訪客")
	gm.AccessLevel = 200
	def := table.All()[0]
	enter := func() *world.QuestInstance {
		inst := world.NewQuestInstance(quest.NextID(), def.ID, def.MapID, -1, true, 0)
		inst.AddPlayer(member.CharID)
		quest.instances[inst.ID] = inst
		member.ShowID = inst.ID
		handler.TeleportPlayer(member.Session, member, 32624, 33054, def.MapID, 5, w.deps)
		w.drain()
		return inst
	}
	gmRun := func(text string) {
		handler.HandleGMCommand(gm.Session, gm, text, w.deps)
		w.drain()
	}

	inst := enter()
	if member.ShowID != inst.ID {
		t.Fatal("進副本的傳送不能退出副本")
	}
	gmRun(".goto 甲")
	gmRun(".recall 訪客")
	if gm.ShowID != inst.ID || guest.ShowID != inst.ID || guest.MapID != def.MapID {
		t.Fatalf("三個人要在同一個副本：%d %d", gm.ShowID, guest.ShowID)
	}
	handler.TeleportPlayer(guest.Session, guest, sweepX, sweepY, sweepMap, 0, w.deps)
	quest.silentExit(gm)
	if guest.ShowID != 0 || gm.ShowID != 0 || !quest.IsQuest(inst.ID) || member.ShowID != inst.ID {
		t.Fatal("訪客離開不能影響副本")
	}
	handler.TeleportPlayer(gm.Session, gm, sweepX, sweepY, sweepMap, 0, w.deps)
	gmRun(".recall 甲")
	if member.ShowID != 0 || member.MapID != sweepMap || quest.IsQuest(inst.ID) {
		t.Fatalf("被傳喚出來就退出副本：show=%d map=%d", member.ShowID, member.MapID)
	}

	inst = enter()
	member.Dead = true
	NewDeathSystem(w.deps).ProcessRestart(member.Session, member)
	if member.ShowID != 0 || quest.IsQuest(inst.ID) {
		t.Fatalf("在副本外復活就退出副本：show=%d map=%d", member.ShowID, member.MapID)
	}
}
