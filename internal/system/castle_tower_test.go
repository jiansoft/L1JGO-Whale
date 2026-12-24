package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// towersIn 列出城堡裡現有的守護塔與皇冠。
func (s *siege) towersIn(castleID int32) (towers, crowns []*world.NpcInfo) {
	for _, n := range s.deps.World.NpcList() {
		switch {
		case !s.castle.CheckInWarArea(castleID, n.X, n.Y, n.MapID):
		case n.Impl == "L1Tower":
			towers = append(towers, n)
		case n.Impl == "L1Crown":
			crowns = append(crowns, n)
		}
	}
	return towers, crowns
}

// breakTower 讓攻方一路打到塔倒下，並等屍體消失。
func (s *siege) breakTower(t *testing.T, tower *world.NpcInfo) {
	t.Helper()
	s.deps.World.UpdatePosition(s.attacker.SessionID, tower.X, tower.Y+1, tower.MapID, 0)
	tower.HP = 1
	for range 200 { // 可能會揮空
		if s.strike(s.attacker, tower.ID, tower.X, tower.Y, false); tower.Dead {
			break
		}
	}
	if !tower.Dead {
		t.Fatal("塔應被打倒")
	}
	respawn := NewNpcRespawnSystem(s.deps.World, s.deps.MapData, s.deps)
	for range 60 {
		respawn.Update(0)
	}
}

// 守護塔倒下後，佔領城堡或攻城結束都會收掉皇冠，在原位放上滿血的新塔，下一場才有塔可打。
func TestGuardianTowerReturnsAfterSiege(t *testing.T) {
	s := newSiege(t)
	pt := s.deps.Castles.Get(1).Tower
	s.npc(t, guardianTower, pt.X, pt.Y)
	ticker := NewCastleWarTickSystem(s.castle)
	open := func() {
		s.info.WarTime = time.Now().Add(-time.Minute)
		s.castle.warEnd[1] = s.info.WarTime.Add(2 * time.Hour)
		ticker.Update(time.Second)
		s.drain()
	}
	fresh := func(when string) *world.NpcInfo {
		t.Helper()
		towers, crowns := s.towersIn(1)
		if len(towers) != 1 || len(crowns) != 0 {
			t.Fatalf("%s：塔 %d 座、皇冠 %d 個，應為 1 與 0", when, len(towers), len(crowns))
		}
		tower := towers[0]
		if tower.Dead || tower.HP != 5000 || tower.HP != tower.MaxHP || tower.X != pt.X || tower.Y != pt.Y || tower.MapID != pt.Map {
			t.Fatalf("%s：塔不是滿血或不在原位：%+v", when, tower)
		}
		if s.deps.MapData.IsPassablePoint(pt.Map, pt.X, pt.Y) {
			t.Fatalf("%s：塔的格子應擋路", when)
		}
		return tower
	}

	// 平時武器與魔法都打不倒塔
	towers, _ := s.towersIn(1)
	s.arm(t, s.attacker)
	s.attacker.ClassType, s.attacker.ClanID, s.attacker.ClanRank = 0, s.red.ClanID, world.ClanRankPrince
	s.deps.World.UpdatePosition(s.attacker.SessionID, pt.X, pt.Y+1, pt.Map, 0)
	for range 20 {
		towers[0].HP = 1
		s.strike(s.attacker, towers[0].ID, pt.X, pt.Y, false)
		s.cast(s.attacker, 4, towers[0].ID) // 光箭
	}
	if towers[0].Dead || s.countNpc(81125) != 0 {
		t.Fatal("平時塔不該倒下")
	}

	open()
	for range 20 { // 還沒宣戰，用魔法也打不倒
		towers[0].HP = 1
		s.cast(s.attacker, 4, towers[0].ID)
	}
	if towers[0].Dead || towers[0].HP != 1 {
		t.Fatalf("沒有宣戰的人不能打倒塔，HP=%d", towers[0].HP)
	}
	s.war.DeclareWar(s.attacker.Session, s.attacker, s.blue.ClanName)
	s.drain()
	s.breakTower(t, towers[0])
	_, crowns := s.towersIn(1)
	if len(crowns) != 1 {
		t.Fatal("塔倒下應出現皇冠")
	}

	// 攻方盟主點皇冠佔領，塔重新出現，換守方可以搶回來
	handler.HandleNpcAction(s.attacker.Session, reqBytes(crowns[0].ID, ""), s.deps)
	s.drain()
	if s.info.OwnerClanID != s.red.ClanID {
		t.Fatal("攻方應佔領城堡")
	}
	tower := fresh("佔領後")

	// 塔又被打倒、沒人點皇冠，攻城時間到
	s.info.OwnerClanID, s.blue.HasCastle, s.red.HasCastle = s.blue.ClanID, 1, 0
	s.war.DeclareWar(s.attacker.Session, s.attacker, s.blue.ClanName)
	s.drain()
	s.breakTower(t, tower)
	s.castle.warEnd[1] = time.Now().Add(-time.Second)
	ticker.Update(time.Second)
	s.drain()
	if s.info.IsWar {
		t.Fatal("攻城應結束")
	}
	tower = fresh("攻城結束後")

	// 下一場攻城戰可以再打
	open()
	s.war.DeclareWar(s.attacker.Session, s.attacker, s.blue.ClanName)
	s.drain()
	s.breakTower(t, tower)

	// 塔還立著就結束，也會補滿血
	s.castle.resetTower(1)
	fresh("第二場").HP = 100
	s.castle.endWar(1, s.info)
	fresh("沒打倒就結束")
}

// 亞丁城有主塔與四座子塔，一起重放；主塔不論編號都要先倒三座子塔才打得動。
func TestAdenTowersReset(t *testing.T) {
	s := newSiege(t)
	aden := s.deps.Castles.Get(adenCastle)
	s.castle.castles[adenCastle] = &handler.CastleInfo{CastleID: adenCastle, Name: aden.Name, IsWar: true}
	first := s.npc(t, guardianTower, aden.Tower.X, aden.Tower.Y) // 開機時放的主塔
	for i, sub := range aden.SubTowers {
		s.npc(t, adenSubTower+int32(i), sub.X, sub.Y).Dead = i == 0
	}
	if s.castle.CanDamageTower(s.attacker, first) {
		t.Fatal("子塔還在時不能打主塔")
	}

	s.castle.resetTower(adenCastle)
	towers, _ := s.towersIn(adenCastle)
	if len(towers) != 5 || s.countNpc(adenMainTower) != 1 || s.countNpc(guardianTower) != 0 {
		t.Fatalf("應有 1 座主塔與 4 座子塔，實際 %d 座", len(towers))
	}
	for _, tower := range towers {
		if tower.Dead || tower.HP <= 0 || tower.HP != tower.MaxHP {
			t.Fatalf("%s 不是滿血", tower.Name)
		}
		if isSubTower(tower.NpcID) {
			sub := aden.SubTowers[tower.NpcID-adenSubTower]
			if tower.X != sub.X || tower.Y != sub.Y || !s.castle.CanDamageTower(s.attacker, tower) {
				t.Fatalf("%s 的位置或規則不對：%d,%d", tower.Name, tower.X, tower.Y)
			}
		}
	}
}

// 沒有這座城、沒有資料時什麼都不做。
func TestResetTowerWithoutData(t *testing.T) {
	s := newSiege(t)
	before := s.deps.World.NpcCount()
	s.castle.resetTower(99)
	s.castle.spawnTower(-1, 1, 1, 4)
	s.deps.Npcs = nil
	s.castle.resetTower(1)
	if s.deps.World.NpcCount() != before {
		t.Fatal("不應多出 NPC")
	}
}
