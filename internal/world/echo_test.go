package world

import (
	"fmt"
	"math/rand/v2"
	stdnet "net"
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/net"
	"go.uber.org/zap"
)

// 隨便走動、轉向、隱身、傳送、進出世界，中間穿插只給某個人的封包：
// 每個人收到的內容與順序，要和每個動作都當場送給附近的人一模一樣。
func TestEchoesArriveInOrder(t *testing.T) {
	for seed := range uint64(30) {
		r := rand.New(rand.NewPCG(seed, 7))
		s, store := NewState(), net.NewSessionStore()
		store.Gather = s.DeliverEchoes
		const people = 250 // 夠多，才會分給幾個核心
		players, online := make([]*PlayerInfo, people), make([]bool, people)
		want, got := make([][]string, people), make([][]string, people)
		for i := range players {
			conn, other := stdnet.Pipe()
			t.Cleanup(func() { conn.Close(); other.Close() })
			id := uint64(i + 1)
			players[i] = &PlayerInfo{
				SessionID: id, Session: net.NewSession(conn, id, 1, 20000, 0, zap.NewNop()), CharID: int32(id), Name: fmt.Sprint(id),
				X: 32600 + r.Int32N(70), Y: 32600 + r.Int32N(70), MapID: 4, ShowID: int32(r.IntN(8) / 7), FindInvis: r.IntN(5) == 0,
			}
			if r.IntN(20) == 0 {
				players[i].AccessLevel = 200
			}
			store.Add(players[i].Session)
		}
		for n := range 6000 {
			i := r.IntN(people)
			p, text := players[i], fmt.Sprint(n)
			switch act := r.IntN(100); {
			case !online[i]:
				online[i] = true
				s.AddPlayer(p)
			case act < 70: // 走一步或轉向
				if act < 60 {
					s.UpdatePosition(p.SessionID, p.X+r.Int32N(3)-1, p.Y+r.Int32N(3)-1, p.MapID, 0)
				}
				s.EachNearbyInShow(p.X, p.Y, p.MapID, p.SessionID, p.ShowID, func(viewer *PlayerInfo) {
					if viewer.CanSee(p) {
						want[viewer.CharID-1] = append(want[viewer.CharID-1], text)
					}
				})
				s.Echo(p, []byte(text))
			case act < 85:
				want[i] = append(want[i], text)
				p.Session.Send([]byte(text))
			case act < 88:
				p.Invisible = !p.Invisible
			case act < 91: // 傳送
				s.UpdatePosition(p.SessionID, 32600+r.Int32N(70), 32600+r.Int32N(70), int16(4+r.IntN(2)), 0)
			case act < 93:
				online[i] = false
				s.RemovePlayer(p.SessionID)
			case act < 97:
				p.Session.FlushOutput()
			default:
				store.FlushAll()
			}
		}
		store.FlushAll()
		for i, p := range players {
			for p.Session.OutQueue.Len() > 0 {
				got[i] = append(got[i], string(p.Session.OutQueue.Pop()))
			}
			if !slices.Equal(got[i], want[i]) {
				at := 0
				for at < len(got[i]) && at < len(want[i]) && got[i][at] == want[i][at] {
					at++
				}
				t.Fatalf("第 %d 次：第 %d 個人收到 %d 個，應該是 %d 個，從第 %d 個開始不同", seed, i, len(got[i]), len(want[i]), at)
			}
		}
		if len(s.noisy) != 0 {
			t.Fatal("分給大家之後還留著動作")
		}
	}
}

// quiet 是沒有真的連出去的連線。
type quiet struct{ stdnet.Conn }

func (quiet) RemoteAddr() stdnet.Addr { return nil }

// 重新登記同一個人、換人用同一條連線時，名單裡每個人剛好一次；不在名單上的不用拿掉。
// 輪到的人當場離開世界：每個人還是都要看到一次，不能漏掉或重複。
func TestAllPlayersWhileTheyLeave(t *testing.T) {
	s := NewState()
	for id := range uint64(10) {
		s.AddPlayer(&PlayerInfo{SessionID: id + 1, CharID: int32(id + 1), Name: fmt.Sprint(id), MapID: 4})
	}
	seen := map[uint64]int{}
	s.AllPlayers(func(p *PlayerInfo) {
		seen[p.SessionID]++
		if p.SessionID%3 == 0 { // 自己離開
			s.RemovePlayer(p.SessionID)
		}
	})
	for id := uint64(1); id <= 10; id++ {
		if seen[id] != 1 {
			t.Errorf("第 %d 個人看到 %d 次", id, seen[id])
		}
	}
}

func TestRosterHoldsEveryoneOnce(t *testing.T) {
	s := NewState()
	a, b, c := &PlayerInfo{SessionID: 1, CharID: 1}, &PlayerInfo{SessionID: 2, CharID: 2}, &PlayerInfo{SessionID: 1, CharID: 3}
	for _, p := range []*PlayerInfo{a, b, a, c} {
		s.AddPlayer(p)
	}
	s.dismiss(a)
	if !slices.Equal(s.roster, []*PlayerInfo{c, b}) && !slices.Equal(s.roster, []*PlayerInfo{b, c}) {
		t.Fatalf("名單應該是乙和丙，卻有 %d 人", len(s.roster))
	}
	s.UpdatePosition(1, 1, 0, 0, 0)
	s.Echo(c, []byte("走")) // 測試用的角色沒有連線，跳過就好
	b.X += cellSize        // 座標還沒登記的，附近有些格子還沒建立
	b.Session = net.NewSession(quiet{}, 2, 1, 1, 0, zap.NewNop())
	s.catchUp(b)
	s.DeliverEchoes()
	s.RemovePlayer(2)
	s.RemovePlayer(1)
	if len(s.roster) != 0 {
		t.Error("都離開了，名單要是空的")
	}
}
