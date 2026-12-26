package world

import "slices"

// Nearby 是一個畫面裡看得到的東西。重複使用同一個，就不用每次重新配置記憶體。
type Nearby struct {
	Players   []*PlayerInfo
	Npcs      []*NpcInfo
	Summons   []*SummonInfo
	Dolls     []*DollInfo
	Hierarchs []*HierarchInfo
	Followers []*FollowerInfo
	Pets      []*PetInfo

	GroundItems   []*GroundItem
	GroundEffects []*GroundEffect
	Doors         []*DoorInfo

	ids []int32
}

// Forget 放掉找到過的玩家，不然離線的人一直不能回收；清單的空間留著重複使用。
func (n *Nearby) Forget() { clear(n.Players[:cap(n.Players)]) }

// LookForUnits 找出 (x, y) 畫面內的玩家、NPC 與跟在玩家身邊的東西，放進 n。
// 只看同一個副本（showID）的，不包括 exclude 這條連線的玩家。
func (s *State) LookForUnits(n *Nearby, x, y int32, mapID int16, exclude uint64, showID int32) {
	n.Players = slices.DeleteFunc(s.aoi.AppendNear(n.Players[:0], x, y, mapID, ViewRange), func(p *PlayerInfo) bool {
		return p.SessionID == exclude || p.ShowID != showID || !inView(p.X, p.Y, x, y)
	})

	n.Npcs, n.Summons, n.Dolls = n.Npcs[:0], n.Summons[:0], n.Dolls[:0]
	n.Hierarchs, n.Followers, n.Pets = n.Hierarchs[:0], n.Followers[:0], n.Pets[:0]
	n.ids = s.npcAoi.AppendNear(n.ids[:0], x, y, mapID, ViewRange)
	for _, id := range n.ids {
		// 這些東西共用同一組編號，一個編號只會是其中一種
		if npc := s.npcs[id]; npc != nil {
			// 屍體消失以後（DeleteTimer 歸零）就看不到了
			if npc.ShowID == showID && (!npc.Dead || npc.DeleteTimer > 0) && inView(npc.X, npc.Y, x, y) {
				n.Npcs = append(n.Npcs, npc)
			}
		} else if sum := s.summons[id]; sum != nil {
			if !sum.Dead && sum.ShowID == showID && inView(sum.X, sum.Y, x, y) {
				n.Summons = append(n.Summons, sum)
			}
		} else if doll := s.dolls[id]; doll != nil {
			if doll.ShowID == showID && inView(doll.X, doll.Y, x, y) {
				n.Dolls = append(n.Dolls, doll)
			}
		} else if h := s.hierarchs[id]; h != nil {
			if h.ShowID == showID && inView(h.X, h.Y, x, y) {
				n.Hierarchs = append(n.Hierarchs, h)
			}
		} else if f := s.followers[id]; f != nil {
			if !f.Dead && f.ShowID == showID && inView(f.X, f.Y, x, y) {
				n.Followers = append(n.Followers, f)
			}
		} else if pet := s.pets[id]; pet != nil {
			if !pet.Dead && pet.ShowID == showID && inView(pet.X, pet.Y, x, y) {
				n.Pets = append(n.Pets, pet)
			}
		}
	}
}

// LookForObjects 找出 (x, y) 畫面內的地面物品、地面技能效果與門，放進 n。
func (s *State) LookForObjects(n *Nearby, x, y int32, mapID int16, showID int32) {
	n.GroundItems = slices.DeleteFunc(s.groundAoi.AppendNear(n.GroundItems[:0], x, y, mapID, ViewRange), func(g *GroundItem) bool {
		return g.ShowID != showID || !inView(g.X, g.Y, x, y)
	})

	n.GroundEffects = n.GroundEffects[:0]
	n.ids = s.effectAoi.AppendNear(n.ids[:0], x, y, mapID, ViewRange)
	for _, id := range n.ids {
		if effect := s.groundEffects[id]; effect != nil && effect.ShowID == showID && inView(effect.X, effect.Y, x, y) {
			n.GroundEffects = append(n.GroundEffects, effect)
		}
	}

	n.Doors = n.Doors[:0]
	n.ids = s.doorAoi.AppendNear(n.ids[:0], x, y, mapID, ViewRange)
	for _, id := range n.ids {
		if door := s.doors[id]; door != nil && inView(door.X, door.Y, x, y) {
			n.Doors = append(n.Doors, door)
		}
	}
}
