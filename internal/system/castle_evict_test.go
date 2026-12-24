package system

import (
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// 開戰時城裡的人被請到附近的村莊：每座城的每個落點都要站得了人，而且在戰區外。
func TestWarStartEvictsToNearbyTown(t *testing.T) {
	s := newSiege(t)
	guest := s.player(t, 3, "路人")
	standable := func(pt data.CastlePoint) bool {
		s.deps.MapData.SetImpassable(pt.Map, pt.X, pt.Y, false)
		return s.deps.MapData.IsPassablePoint(pt.Map, pt.X, pt.Y)
	}
	for id := range int32(s.deps.Towns.Count()) { // 血盟傳送卷軸也用這些落點
		town := s.deps.Towns.Get(id + 1)
		for _, loc := range town.Return {
			if !standable(castlePoint(loc[0], loc[1], town.MapID)) {
				t.Errorf("%s的落點 %v 站不了人", town.Name, loc)
			}
		}
	}
	for _, castle := range s.deps.Castles.All() {
		points := slices.Clone(castle.Getback)
		if town := s.deps.Towns.Get(castle.GetbackTown); town != nil {
			for _, loc := range town.Return {
				points = append(points, castlePoint(loc[0], loc[1], town.MapID))
			}
		}
		if len(points) < 3 {
			t.Fatalf("%s沒有落點", castle.Name)
		}
		for _, pt := range points {
			if !standable(pt) || s.deps.Castles.GetCastleIDByArea(pt.X, pt.Y, pt.Map) != 0 {
				t.Errorf("%s的落點 %+v 不能用", castle.Name, pt)
			}
		}
		for range 20 { // 落點是隨機的
			s.deps.World.UpdatePosition(guest.SessionID, castle.Tower.X, castle.Tower.Y, castle.Tower.Map, 0)
			s.castle.teleportNonClanPlayers(castle.ID, s.info)
			s.drain()
			if here := castlePoint(guest.X, guest.Y, guest.MapID); !slices.Contains(points, here) {
				t.Fatalf("%s把人送到 %+v", castle.Name, here)
			}
		}
	}
}

// 開戰趕人時，城盟成員與 GM 留在原地，內城裡的外人也要離開。
func TestWarStartKeepsOwnersAndGMs(t *testing.T) {
	s := newSiege(t)
	cfg := s.deps.Castles.Get(1)
	gm, inner, corpse := s.player(t, 3, "管理員"), s.player(t, 4, "內城路人"), s.player(t, 5, "屍體")
	gm.AccessLevel, corpse.Dead = 200, true
	for i, p := range []*world.PlayerInfo{s.attacker, s.keeper, gm, inner, corpse} {
		s.deps.World.UpdatePosition(p.SessionID, cfg.Tower.X+int32(i), cfg.Tower.Y, cfg.Tower.Map, 0)
	}
	s.deps.World.UpdatePosition(inner.SessionID, 32731, 32810, cfg.InnerMap, 0)

	s.info.WarTime = time.Now().Add(-time.Minute)
	s.castle.warEnd[1] = s.info.WarTime.Add(2 * time.Hour)
	NewCastleWarTickSystem(s.castle).Update(time.Second)
	if !s.info.IsWar {
		t.Fatal("時間到了應開戰")
	}
	for _, tt := range []struct {
		p     *world.PlayerInfo
		stays bool
	}{{s.attacker, false}, {s.keeper, true}, {gm, true}, {inner, false}, {corpse, true}} {
		if got := s.castle.CheckInWarArea(1, tt.p.X, tt.p.Y, tt.p.MapID); got != tt.stays {
			t.Errorf("%s 還在城裡 %v，應為 %v", tt.p.Name, got, tt.stays)
		}
	}
}

func castlePoint(x, y int32, mapID int16) data.CastlePoint {
	return data.CastlePoint{X: x, Y: y, Map: mapID}
}
