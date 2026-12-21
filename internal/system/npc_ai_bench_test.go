package system

import (
	"net"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	gonet "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func BenchmarkNpcAISystemUpdate(b *testing.B) {
	for _, tc := range []struct {
		name    string
		npcs    int
		players int
		maps    int
	}{
		{"30k_npcs_0_players", 30000, 0, 50},
		{"30k_npcs_5_players", 30000, 5, 50},
		{"30k_npcs_50_players", 30000, 50, 50},
	} {
		b.Run(tc.name, func(b *testing.B) {
			ws := world.NewState()
			for i := 0; i < tc.npcs; i++ {
				m := int16(i % tc.maps)
				impl := "L1Monster"
				if i%10 == 0 {
					impl = "L1Guard"
				} else if i%15 == 0 {
					impl = "L1Npc"
				}
				x := int32(32700 + (i%200)*3)
				y := int32(32700 + ((i/200)%200)*3)
				ws.AddNpc(&world.NpcInfo{
					ID:         int32(100000 + i),
					NpcID:      int32(1000 + i%100),
					Impl:       impl,
					X:          x,
					Y:          y,
					SpawnX:     x,
					SpawnY:     y,
					MapID:      m,
					SpawnMapID: m,
					HP:         100,
					MaxHP:      100,
					Agro:       true,
				})
			}
			for i := 0; i < tc.players; i++ {
				m := int16(i % 5)
				c1, c2 := net.Pipe()
				c2.Close()
				sess := gonet.NewSession(c1, uint64(i+1), 8, 8, 0, zap.NewNop())
				sess.Close()
				ws.AddPlayer(&world.PlayerInfo{
					SessionID: uint64(i + 1),
					Session:   sess,
					CharID:    int32(i + 1),
					Name:      "p",
					X:         32800 + int32(i*10),
					Y:         32800,
					MapID:     m,
					HP:        500,
					MaxHP:     500,
					Level:     50,
				})
			}
			deps := &handler.Deps{World: ws, Scripting: scripting.NewEngine(zap.NewNop()), Log: zap.NewNop()}
			sys := NewNpcAISystem(ws, deps)

			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				sys.Update(200 * time.Millisecond)
			}
		})
	}
}
