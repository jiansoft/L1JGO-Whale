package system

import (
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

const (
	trapGroundGfx = 7    // 陷阱在 GM 畫面上的地上圖示（Java: S_Trap）
	hpBarHidden   = 0xFF // 收起血條
)

// trapNames 是各種陷阱顯示的名稱。
var trapNames = map[int32]string{1: "傷害陷阱", 2: "治療陷阱", 3: "怪物陷阱", 4: "中毒陷阱", 5: "技能陷阱", 6: "傳送陷阱"}

// updateTrapVisibility 顯示或移除 GM 畫面上的陷阱（.showtrap）。
func (s *VisibilitySystem) updateTrapVisibility(p *world.PlayerInfo) {
	if !p.ShowTraps && len(p.Known.Traps) == 0 {
		return
	}
	current := make(map[int32]struct{})
	if p.ShowTraps {
		for _, trap := range s.deps.TrapMgr.GetTrapsInScreen(p.X, p.Y, p.MapID) {
			pos := world.KnownPos{X: trap.X, Y: trap.Y}
			known, ok := p.Known.Traps[trap.ID]
			if ok && known != pos {
				continue // 重生到別的位置：下面先移除，下一次再顯示
			}
			current[trap.ID] = struct{}{}
			if !ok {
				handler.SendDropItem(p.Session, &world.GroundItem{
					ID: trap.ID, X: trap.X, Y: trap.Y, Count: 1, GrdGfx: trapGroundGfx, Name: trapNames[trap.Template.Type],
				})
				p.Known.Traps[trap.ID] = pos
			}
		}
	}
	for id := range p.Known.Traps {
		if _, still := current[id]; !still {
			handler.SendRemoveObject(p.Session, id)
			delete(p.Known.Traps, id)
		}
	}
}

// updateHPBars 更新 GM 畫面上怪物、玩家、召喚獸與寵物的血條（.hpbar），只在血量百分比改變時送出。
func (s *VisibilitySystem) updateHPBars(p *world.PlayerInfo) {
	bars := p.Known.HPBars
	if !p.HPBars {
		for id := range bars {
			handler.SendHpMeter(p.Session, id, hpBarHidden)
		}
		clear(bars)
		return
	}
	current := make(map[int32]struct{})
	show := func(id, hp, maxHP int32) {
		current[id] = struct{}{}
		ratio := int16(world.CalcHPPercent(hp, maxHP))
		if last, ok := bars[id]; ok && last == ratio {
			return
		}
		bars[id] = ratio
		handler.SendHpMeter(p.Session, id, ratio)
	}

	for id := range p.Known.Npcs {
		if npc := s.world.GetNpc(id); npc != nil && !npc.Dead && npc.Impl == "L1Monster" {
			show(id, npc.HP, npc.MaxHP)
		}
	}
	// 隊友、自己的召喚獸與寵物本來就有血條，由隊伍與同伴系統更新
	party := s.world.Parties.GetParty(p.CharID)
	for id := range p.Known.Players {
		if party != nil && party == s.world.Parties.GetParty(id) {
			delete(bars, id)
			continue
		}
		if other := s.world.GetByCharID(id); other != nil && !other.Dead {
			show(id, other.HP, other.MaxHP)
		}
	}
	for id := range p.Known.Summons {
		if sum := s.world.GetSummon(id); sum != nil && !sum.Dead && sum.OwnerCharID != p.CharID {
			show(id, sum.HP, sum.MaxHP)
		}
	}
	for id := range p.Known.Pets {
		if pet := s.world.GetPet(id); pet != nil && !pet.Dead && pet.OwnerCharID != p.CharID {
			show(id, pet.HP, pet.MaxHP)
		}
	}
	for id := range bars { // 死亡或離開畫面
		if _, still := current[id]; !still {
			handler.SendHpMeter(p.Session, id, hpBarHidden)
			delete(bars, id)
		}
	}
}
