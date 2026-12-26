package system

import (
	"runtime"
	"slices"
	"sync"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

const (
	// visibilityTurns 是每個玩家隔幾個 tick 更新一次畫面。
	// 每個 tick 只更新其中一份人，才不會全部擠在同一圈。
	visibilityTurns = 2
	// visibilityWorkers 是最多同時用幾個 goroutine 更新畫面。
	visibilityWorkers = 8
	// visibilityShare 是一個 goroutine 至少更新幾個人；人少時分開做反而比較慢。
	visibilityShare = 32
	// visibilitySkip 是對照上次的順序時，最多往後找幾個人。
	visibilitySkip = 8
)

// VisibilitySystem 處理所有實體的 AOI（Area of Interest）進出視野。
// 對應 Java 的 8 個 UpdateObject 定時線程（每 350ms 掃描一次可見物件）。
// Phase 3（PostUpdate），每個玩家每 2 tick（400ms）更新一次。
//
// HandleMove 只負責廣播 S_MoveCharPacket + 格子封鎖（匹配 Java C_MoveChar）。
// 所有實體的出現/消失封包由本系統統一處理。
//
// 一個玩家的畫面只會讀世界的狀態、寫自己的 Known 與連線，所以可以好幾個人同時更新；
// 這段時間主迴圈在等，不會有別的程式改到世界。會改到世界的事（怪物現身）留到最後一個一個做。
type VisibilitySystem struct {
	world  *world.State
	deps   *handler.Deps
	ticks  uint64
	turn   []*world.PlayerInfo // 這個 tick 要更新的人
	sights []*sight
}

// sight 是一個 goroutine 更新畫面時用的空間，重複使用才不用一直配置記憶體。
type sight struct {
	world  *world.State
	near   world.Nearby
	still  map[int32]struct{}
	lurked []encounter
	seen   []*world.PlayerInfo // 這次看到的玩家
	missed []*world.PlayerInfo // 上次看到，這次還沒找到的玩家
}

// encounter 是看得到躲著的怪物的玩家，靠近時牠會現身。
type encounter struct {
	player *world.PlayerInfo
	npc    *world.NpcInfo
}

func NewVisibilitySystem(ws *world.State, deps *handler.Deps) *VisibilitySystem {
	s := &VisibilitySystem{world: ws, deps: deps}
	for range min(runtime.GOMAXPROCS(0), visibilityWorkers) {
		s.sights = append(s.sights, &sight{world: ws, still: map[int32]struct{}{}})
	}
	return s
}

func (s *VisibilitySystem) Phase() coresys.Phase { return coresys.PhasePostUpdate }

func (s *VisibilitySystem) Update(_ time.Duration) {
	s.ticks++
	s.turn = s.turn[:0]
	s.world.AllPlayers(func(p *world.PlayerInfo) {
		if p.Known != nil && p.SessionID%visibilityTurns == s.ticks%visibilityTurns {
			s.turn = append(s.turn, p)
		}
	})
	s.refresh(s.turn...)
	clear(s.turn) // 不要留著已經離線的人
}

// refresh 更新這些玩家的畫面。
func (s *VisibilitySystem) refresh(players ...*world.PlayerInfo) {
	workers := max(1, min(len(s.sights), len(players)/visibilityShare))
	var wg sync.WaitGroup
	for i, eye := range s.sights[:workers] {
		look := func() {
			for k := i; k < len(players); k += workers {
				eye.refresh(players[k])
			}
		}
		if i == workers-1 { // 最後一份自己做
			look()
		} else {
			wg.Go(look)
		}
	}
	wg.Wait()

	for _, eye := range s.sights[:workers] {
		for _, e := range eye.lurked {
			s.approachHiddenNpc(e.player, e.npc)
		}
		clear(eye.lurked)
		eye.lurked = eye.lurked[:0]
	}
	for _, p := range players {
		s.updateTrapVisibility(p)
		s.updateHPBars(p)
	}
}

// refresh 更新一個玩家的畫面。會同時在好幾個 goroutine 執行，不可以改到這個玩家以外的東西。
func (s *sight) refresh(p *world.PlayerInfo) {
	ws, sess, known, near := s.world, p.Session, p.Known, &s.near
	masterName := func(charID int32) string {
		if m := ws.GetByCharID(charID); m != nil {
			return m.Name
		}
		return ""
	}

	ws.LookForUnits(near, p.X, p.Y, p.MapID, p.SessionID, p.ShowID)
	s.updatePlayers(p)
	track(s, p, known.Npcs, near.Npcs, func(npc *world.NpcInfo) (int32, int32, int32) { return npc.ID, npc.X, npc.Y }, func(npc *world.NpcInfo) {
		// Java onPerceive: 死亡 NPC 以 status=8 發送，活 NPC 以 status=0 發送
		if npc.Dead {
			handler.SendNpcDeadPack(sess, npc) // 屍體姿態
		} else {
			handler.SendNpcPack(sess, npc)
		}
	}, func(npc *world.NpcInfo) {
		if npc.HiddenStatus != world.NpcHiddenNone {
			s.lurked = append(s.lurked, encounter{p, npc})
		}
	})
	track(s, p, known.Summons, near.Summons, func(sum *world.SummonInfo) (int32, int32, int32) { return sum.ID, sum.X, sum.Y }, func(sum *world.SummonInfo) {
		handler.SendSummonPack(sess, sum, sum.OwnerCharID == p.CharID, masterName(sum.OwnerCharID))
	}, nil)
	track(s, p, known.Dolls, near.Dolls, func(doll *world.DollInfo) (int32, int32, int32) { return doll.ID, doll.X, doll.Y }, func(doll *world.DollInfo) {
		handler.SendDollPack(sess, doll, masterName(doll.OwnerCharID))
	}, nil)
	track(s, p, known.Hierarchs, near.Hierarchs, func(h *world.HierarchInfo) (int32, int32, int32) { return h.ID, h.X, h.Y }, func(h *world.HierarchInfo) {
		handler.SendHierarchPack(sess, h, masterName(h.OwnerCharID))
	}, nil)
	track(s, p, known.Followers, near.Followers, func(f *world.FollowerInfo) (int32, int32, int32) { return f.ID, f.X, f.Y }, func(f *world.FollowerInfo) {
		handler.SendFollowerPack(sess, f)
	}, nil)
	track(s, p, known.Pets, near.Pets, func(pet *world.PetInfo) (int32, int32, int32) { return pet.ID, pet.X, pet.Y }, func(pet *world.PetInfo) {
		handler.SendPetPack(sess, pet, pet.OwnerCharID == p.CharID, masterName(pet.OwnerCharID))
	}, nil)

	ws.LookForObjects(near, p.X, p.Y, p.MapID, p.ShowID)
	track(s, p, known.GroundItems, near.GroundItems, func(g *world.GroundItem) (int32, int32, int32) { return g.ID, g.X, g.Y }, func(g *world.GroundItem) {
		handler.SendDropItem(sess, g)
	}, nil)
	track(s, p, known.GroundEffects, near.GroundEffects, func(e *world.GroundEffect) (int32, int32, int32) { return e.ID, e.X, e.Y }, func(e *world.GroundEffect) {
		handler.SendGroundEffectPack(sess, e)
	}, nil)
	track(s, p, known.Doors, near.Doors, func(d *world.DoorInfo) (int32, int32, int32) { return d.ID, d.X, d.Y }, func(d *world.DoorInfo) {
		handler.SendDoorPerceive(sess, d)
	}, nil)
}

// track 讓 known 跟上畫面上現在有的東西：第一次看到的呼叫 appear，本來就看得到的呼叫 stay（可以是 nil），
// 離開的從畫面移除。
func track[T any](s *sight, p *world.PlayerInfo, known map[int32]world.KnownPos, near []T, at func(T) (id, x, y int32), appear, stay func(T)) {
	for _, v := range near {
		id, x, y := at(v)
		if _, ok := known[id]; !ok {
			appear(v)
			known[id] = world.KnownPos{X: x, Y: y}
		} else if stay != nil {
			stay(v)
		}
	}
	gone := len(known) - len(near) // near 都在 known 裡，多出來的就是離開的
	if gone == 0 {
		return
	}
	clear(s.still)
	for _, v := range near {
		id, _, _ := at(v)
		s.still[id] = struct{}{}
	}
	for id := range known {
		if _, ok := s.still[id]; ok {
			continue
		}
		handler.SendRemoveObject(p.Session, id)
		delete(known, id)
		if gone--; gone == 0 {
			return
		}
	}
}

// updatePlayers 更新畫面上的其他玩家；隱身的人不會出現。
//
// 上千人擠在一起時，幾乎每個人都和上次一樣，順序也差不多。照上次的順序比對就能認出來，
// 對不上的才查 known。
func (s *sight) updatePlayers(p *world.PlayerInfo) {
	known, last := p.Known.Players, p.Known.LastPlayers
	if len(last) != len(known) {
		last = nil
	}
	s.seen, s.missed = s.seen[:0], s.missed[:0]
	for _, other := range s.near.Players {
		k := slices.Index(last[:min(visibilitySkip, len(last))], other)
		seen := k >= 0
		if seen {
			s.missed = append(s.missed, last[:k]...)
			last = last[k+1:]
		} else {
			_, seen = known[other.CharID]
		}
		if !p.CanSee(other) {
			// 之前看得到、現在隱身了，從畫面移除
			if seen {
				handler.SendRemoveObject(p.Session, other.CharID)
				delete(known, other.CharID)
			}
			continue
		}
		s.seen = append(s.seen, other)
		if seen {
			continue
		}
		// 新進入視野
		handler.ShowPlayer(p, other, s.world)
		known[other.CharID] = world.KnownPos{X: other.X, Y: other.Y}

		// 同步毒/詛咒色調（讓新進入視野的玩家看到正確的中毒視覺）
		if other.PoisonType > 0 {
			if other.PoisonType == 4 {
				handler.SendPoison(p.Session, other.CharID, 2) // 灰色（麻痺毒已麻痺）
			} else {
				handler.SendPoison(p.Session, other.CharID, 1) // 綠色（傷害/沉默/麻痺延遲）
			}
		}
		if other.CurseType > 0 {
			handler.SendPoison(p.Session, other.CharID, 2) // 灰色（詛咒麻痺）
		}
	}
	visible := len(s.seen)
	leave := func(id int32) {
		if other := s.world.GetByCharID(id); other == nil || !p.InView(other) {
			handler.SendRemoveObject(p.Session, id)
			delete(known, id)
		}
	}
	for _, list := range [][]*world.PlayerInfo{s.missed, last} {
		for _, other := range list {
			if len(known) == visible { // 離開的都找到了
				break
			}
			if _, ok := known[other.CharID]; ok {
				leave(other.CharID)
			}
		}
	}
	for id := range known { // 沒有上次的清單可以對照時
		if len(known) == visible {
			break
		}
		leave(id)
	}
	clear(p.Known.LastPlayers)
	p.Known.LastPlayers = append(p.Known.LastPlayers[:0], s.seen...)
}

func (s *VisibilitySystem) approachHiddenNpc(p *world.PlayerInfo, npc *world.NpcInfo) bool {
	if !npcShouldAppearForPlayerLikeJava(npc, p) {
		return !p.Invisible && npcSwoopForFood(s.deps, npc)
	}
	return npcAppearOnGroundLikeJava(npc, s.world, p)
}
