package system

// 直接呼叫各系統的匯出方法，帶入格式正確但內容無效或過期的參數
//（處理器通常先擋掉，系統本身仍不可 panic 或弄壞背包）。

import (
	"math/rand/v2"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

type argGen struct {
	s      *sweepWorld
	player *world.PlayerInfo
	item   *world.InvItem
}

func (g *argGen) intn(n int) int { return g.s.rng.IntN(n) }

func (g *argGen) number() int64 {
	switch g.intn(4) {
	case 0:
		return int64([]int{0, 1, 2, 3, 5, -1, 8, 10, 50, 100}[g.intn(10)])
	case 1:
		if g.item != nil {
			return int64(g.item.ObjectID)
		}
		return 0
	default:
		return int64(g.s.pick() % 1_000_000)
	}
}

func (g *argGen) npc() *world.NpcInfo {
	list := g.s.deps.World.NpcList()
	if len(list) == 0 || g.intn(8) == 0 {
		return &world.NpcInfo{ID: 1, NpcID: 45005, Impl: "L1Monster", MapID: g.player.MapID, X: g.player.X, Y: g.player.Y, HP: 1, MaxHP: 1}
	}
	return list[g.intn(len(list))]
}

func (g *argGen) skill() *data.SkillInfo {
	all := g.s.deps.Skills.All()
	return all[g.intn(len(all))]
}

// value 依型別產生參數；回傳 false 表示此型別無法產生。
func (g *argGen) value(typ reflect.Type, depth int) (reflect.Value, bool) {
	switch typ {
	case reflect.TypeFor[*net.Session]():
		return reflect.ValueOf(g.player.Session), true
	case reflect.TypeFor[*world.PlayerInfo]():
		if g.intn(4) == 0 {
			return reflect.ValueOf(g.s.players[g.intn(len(g.s.players))]), true
		}
		return reflect.ValueOf(g.player), true
	case reflect.TypeFor[*world.NpcInfo]():
		return reflect.ValueOf(g.npc()), true
	case reflect.TypeFor[*world.InvItem]():
		items := g.player.Inv.Items
		if len(items) == 0 || g.intn(8) == 0 {
			g.item = &world.InvItem{ObjectID: 1, ItemID: 40010, Count: 1, Name: "不在背包"}
		} else {
			g.item = items[g.intn(len(items))]
		}
		return reflect.ValueOf(g.item), true
	case reflect.TypeFor[*data.ItemInfo]():
		id := int32(40010)
		if g.item != nil {
			id = g.item.ItemID
		}
		if info := g.s.deps.Items.Get(id); info != nil {
			return reflect.ValueOf(info), true
		}
		return reflect.ValueOf(g.s.deps.Items.Get(40010)), true
	case reflect.TypeFor[*data.SkillInfo]():
		return reflect.ValueOf(g.skill()), true
	case reflect.TypeFor[time.Duration]():
		return reflect.ValueOf(200 * time.Millisecond), true
	case reflect.TypeFor[*rand.Rand]():
		return reflect.ValueOf(g.s.rng), true
	}
	v := reflect.New(typ).Elem()
	switch typ.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(g.number())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if typ.Kind() == reflect.Uint64 && g.intn(2) == 0 {
			v.SetUint(g.s.players[g.intn(len(g.s.players))].SessionID)
		} else {
			v.SetUint(uint64(g.intn(300)))
		}
	case reflect.Bool:
		v.SetBool(g.intn(2) == 0)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(float64(g.intn(3)))
	case reflect.String:
		v.SetString(g.s.word())
	case reflect.Slice:
		n := g.intn(3)
		v.Set(reflect.MakeSlice(typ, 0, n))
		for range n {
			e, ok := g.value(typ.Elem(), depth+1)
			if !ok {
				return v, false
			}
			v.Set(reflect.Append(v, e))
		}
	case reflect.Struct:
		for i := range typ.NumField() {
			if f := v.Field(i); f.CanSet() && depth < 2 {
				if e, ok := g.value(f.Type(), depth+1); ok {
					f.Set(e)
				}
			}
		}
	case reflect.Pointer:
		if depth >= 2 || typ.Elem().Kind() != reflect.Struct {
			return v, false
		}
		e, ok := g.value(typ.Elem(), depth+1)
		if !ok {
			return v, false
		}
		v.Set(reflect.New(typ.Elem()))
		v.Elem().Set(e)
	default:
		return v, false
	}
	return v, true
}

// precondition 是呼叫端必須先驗證數量的內部原語，不在掃描範圍。
var precondition = map[string]bool{"TransferItem": true, "TransferGold": true}

// scramble 隨機改動幾個狀態欄位，模擬各種進行中的流程。身分、位置與血量不動。
func (g *argGen) scramble(p *world.PlayerInfo) {
	keep := []string{"CharID", "SessionID", "MapID", "X", "Y", "HP", "MP", "MaxHP", "MaxMP", "ShowID", "Level", "ClassType", "ElixirStats"}
	v := reflect.ValueOf(p).Elem()
	for range 4 {
		i := g.intn(v.NumField())
		f := v.Field(i)
		if !f.CanSet() || slices.Contains(keep, v.Type().Field(i).Name) {
			continue
		}
		switch f.Kind() {
		case reflect.Bool:
			f.SetBool(!f.Bool())
		case reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			if e, ok := g.value(f.Type(), 2); ok {
				f.Set(e)
			}
		}
	}
}

// companions 在玩家身邊放召喚獸、寵物、魔法娃娃、祭司與隨從。
func (g *argGen) companions(p *world.PlayerInfo) {
	ws := g.s.deps.World
	id := func() int32 {
		n := world.NextNpcID()
		g.s.ids = append(g.s.ids, n)
		return n
	}
	ws.AddSummon(&world.SummonInfo{ID: id(), OwnerCharID: p.CharID, NpcID: 45005, Level: 10, HP: 50, MaxHP: 100, X: p.X, Y: p.Y, MapID: p.MapID})
	ws.AddPet(&world.PetInfo{ID: id(), OwnerCharID: p.CharID, NpcID: 45042, Name: "狗", Level: 10, HP: 50, MaxHP: 100, X: p.X, Y: p.Y, MapID: p.MapID})
	ws.AddDoll(&world.DollInfo{ID: id(), OwnerCharID: p.CharID, X: p.X, Y: p.Y, MapID: p.MapID, TimerTicks: 2})
	ws.AddHierarch(&world.HierarchInfo{ID: id(), OwnerCharID: p.CharID, X: p.X, Y: p.Y, MapID: p.MapID})
	ws.AddFollower(&world.FollowerInfo{ID: id(), OwnerCharID: p.CharID, X: p.X, Y: p.Y, MapID: p.MapID})
}

func TestSystemMethodsTolerateStaleArguments(t *testing.T) {
	s := newSweepWorld(t, 7)
	d := s.deps
	ws := d.World

	systems := map[string]any{
		"skill": s.skill, "combat": s.combat, "npcAI": s.npcAI, "compAI": s.compAI,
		"groundEffect": NewGroundEffectSystem(ws, d), "scrollTeleport": NewScrollTeleportSystem(ws, d),
		"craftTrade": NewCraftTradeSystem(ws, d), "buffTick": NewBuffTickSystem(ws, d),
		"visibility": NewVisibilitySystem(ws, d), "regen": NewRegenSystem(ws, d.Scripting, d.Houses, d.Config),
		"npcRespawn": NewNpcRespawnSystem(ws, d.MapData, d),
	}
	deps := reflect.ValueOf(d).Elem()
	for i := range deps.NumField() {
		f := deps.Field(i)
		if f.Kind() != reflect.Interface && f.Kind() != reflect.Pointer || f.IsNil() {
			continue
		}
		val := f.Interface()
		typ := reflect.TypeOf(val)
		if typ.Kind() == reflect.Pointer && strings.HasSuffix(typ.Elem().PkgPath(), "/internal/system") {
			systems[deps.Type().Field(i).Name] = val
		}
	}
	names := make([]string, 0, len(systems))
	for n := range systems {
		names = append(names, n)
	}
	slices.Sort(names)

	g := &argGen{s: s}
	seen := map[string]bool{}
	calls := 0
	for round := range 110 {
		s.arrange(t, round)
		if round%2 == 0 {
			g.player = s.players[0]
			g.companions(s.players[0])
		}
		for _, name := range names {
			sys := reflect.ValueOf(systems[name])
			for i := range sys.NumMethod() {
				method := sys.Type().Method(i).Name
				if precondition[method] {
					continue
				}
				fn := sys.Method(i)
				g.player, g.item = s.players[0], nil
				if g.intn(5) == 0 {
					g.player = s.players[g.intn(len(s.players))]
				}
				if ws.GetByCharID(g.player.CharID) == nil {
					ws.AddPlayer(g.player)
				}
				if g.intn(6) == 0 {
					g.scramble(g.player)
				}
				args := make([]reflect.Value, 0, fn.Type().NumIn())
				ok := !fn.Type().IsVariadic()
				for a := 0; ok && a < fn.Type().NumIn(); a++ {
					var v reflect.Value
					v, ok = g.value(fn.Type().In(a), 0)
					args = append(args, v)
				}
				if !ok {
					continue
				}
				label := name + "." + method
				func() {
					defer func() {
						if r := recover(); r != nil && !seen[label] {
							seen[label] = true
							stack := string(debug.Stack())
							if at := strings.Index(stack, "panic("); at >= 0 {
								stack = stack[at:]
							}
							lines := strings.Split(stack, "\n")
							t.Errorf("%s panic：%v\n%s", label, r, strings.Join(lines[:min(8, len(lines))], "\n"))
						}
					}()
					fn.Call(args)
				}()
				calls++
				for _, m := range s.players {
					checkBag(t, label, m)
				}
				s.drain()
			}
		}
		if t.Failed() {
			break
		}
	}
	t.Logf("%d 個系統，呼叫 %d 次", len(names), calls)
}
