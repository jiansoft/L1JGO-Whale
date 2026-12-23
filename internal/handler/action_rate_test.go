package handler

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/data/datatest"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func rateTestDeps(t *testing.T) (*Deps, *observer.ObservedLogs) {
	t.Helper()
	sprs, err := datatest.Sprs()
	if err != nil {
		t.Fatal(err)
	}
	core, logs := observer.New(zap.WarnLevel)
	cfg := &config.Config{RateLimit: config.RateLimitConfig{Enabled: true, AttackTolerance: 125}}
	return &Deps{World: world.NewState(), Combat: &captureCombatQueue{}, Config: cfg, SprTable: sprs, Log: zap.New(core)}, logs
}

var testSpeeds = []struct {
	name        string
	move, brave byte
	third       bool
}{
	{name: "一般"}, {name: "加速", move: 1}, {name: "緩速", move: 2}, {name: "勇敢藥水", move: 1, brave: 1},
	{name: "精靈餅乾", move: 1, brave: 3}, {name: "風之疾走", move: 1, brave: 4}, {name: "超級加速", move: 1, brave: 5},
	{name: "加速、勇敢藥水與巧克力蛋糕", move: 1, brave: 1, third: true},
}

// 正常玩家以理論攻速連打，不論外型、武器與加速狀態都不能被擋；網路卡頓後擠在一起的攻擊也一樣。
func TestNormalAttackSpeedIsNeverBlocked(t *testing.T) {
	deps, logs := rateTestDeps(t)
	polys, err := datatest.Polymorphs()
	if err != nil {
		t.Fatal(err)
	}
	gfx := []int32{0, 1, 61, 48, 138, 37, 734, 1186, 2786, 2796, 6658, 6661, 6671, 6650, 999999}
	for id := range int32(13000) {
		if polys.GetByID(id) != nil {
			gfx = append(gfx, id)
		}
	}
	if len(gfx) < 200 {
		t.Fatalf("變身資料太少：%d", len(gfx))
	}
	for _, id := range gfx {
		for _, weapon := range []byte{0, 4, 11, 20, 24, 40, 46, 50, 54, 58, 62} {
			for _, speed := range testSpeeds {
				p := &world.PlayerInfo{Name: "甲", ClassID: id, CurrentWeapon: weapon, MoveSpeed: speed.move, BraveSpeed: speed.brave}
				if speed.third {
					p.AddBuff(&world.ActiveBuff{SkillID: SkillStatusThirdSpeed, TicksLeft: 100})
				}
				interval := attackInterval(p, deps.SprTable)
				now := time.Unix(1000, 0)
				for i := range 60 {
					arrive := now
					if i >= 30 && now.Before(time.Unix(1000, 0).Add(30*interval+2*time.Second)) {
						arrive = time.Unix(1000, 0).Add(30*interval + 2*time.Second) // 卡頓兩秒，封包一起到達
					}
					if !allowAttack(p, deps, arrive) {
						t.Fatalf("外型 %d 武器 %d %s：第 %d 下被誤擋（間隔 %v）", id, weapon, speed.name, i, interval)
					}
					now = now.Add(interval)
				}
			}
		}
	}
	if logs.Len() != 0 {
		t.Fatalf("正常攻擊不該寫日誌：%v", logs.All())
	}
}

// 改過的客戶端每秒送 50 次攻擊，實際只算理論攻速的 1.25 倍左右。
func TestSpeedHackAttacksAreDropped(t *testing.T) {
	deps, logs := rateTestDeps(t)
	p := &world.PlayerInfo{Name: "外掛", ClassID: 61, CurrentWeapon: 4} // 騎士持劍，一下 880 毫秒
	if got := attackInterval(p, deps.SprTable); got != 880*time.Millisecond {
		t.Fatalf("騎士持劍的攻擊時間 %v", got)
	}
	start, hits := time.Unix(1000, 0), 0
	for i := range 3000 {
		if allowAttack(p, deps, start.Add(time.Duration(i)*20*time.Millisecond)) {
			hits++
		}
	}
	if hits < 85 || hits > 89 { // 60 秒 ÷ 704 毫秒 ≈ 85，加上累積額度 2 秒
		t.Fatalf("60 秒內放行 %d 下", hits)
	}
	if logs.Len() != 3 {
		t.Fatalf("日誌應只在第 10、100、1000 次各寫一筆，實際 %d", logs.Len())
	}
}

func TestRateCheckExemptions(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(*world.PlayerInfo, *config.RateLimitConfig)
		limited bool
	}{
		{"一般玩家", func(*world.PlayerInfo, *config.RateLimitConfig) {}, true},
		{"設定低於 100 以 100 計算", func(_ *world.PlayerInfo, c *config.RateLimitConfig) { c.AttackTolerance = 1 }, true},
		{"GM", func(p *world.PlayerInfo, _ *config.RateLimitConfig) { p.AccessLevel = gmAccessLevel }, false},
		{"寵物競速", func(p *world.PlayerInfo, _ *config.RateLimitConfig) { p.MapID = PolyRaceMapID }, false},
		{"設為 0", func(_ *world.PlayerInfo, c *config.RateLimitConfig) { c.AttackTolerance = 0 }, false},
		{"流量限制關閉", func(_ *world.PlayerInfo, c *config.RateLimitConfig) { c.Enabled = false }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps, _ := rateTestDeps(t)
			p := &world.PlayerInfo{Name: "甲", ClassID: 61}
			tt.setup(p, &deps.Config.RateLimit)
			now, hits := time.Unix(1000, 0), 0
			for range 100 {
				if allowAttack(p, deps, now) {
					hits++
				}
			}
			if limited := hits < 100; limited != tt.limited {
				t.Fatalf("同一刻 100 下放行 %d", hits)
			}
		})
	}
}

// 走封包流程：狂送攻擊只有少數排入戰鬥；狂送移動每一步都要生效，只留下日誌。
func TestPacketFloodLimitsAttacksButNotMoves(t *testing.T) {
	deps, logs := rateTestDeps(t)
	sess := newHandlerTestSession(t, 1)
	p := &world.PlayerInfo{SessionID: sess.ID, Session: sess, CharID: 1, Name: "甲", ClassID: 61, X: 32000, Y: 32000, MapID: 4,
		Inv: world.NewInventory(), Known: world.NewKnownEntities()}
	deps.World.AddPlayer(p)

	for range 100 {
		HandleAttack(sess, attackReader(5), deps)
		HandleFarAttack(sess, attackReader(5), deps) // 近戰與遠攻共用額度
	}
	if got := len(deps.Combat.(*captureCombatQueue).requests); got < 1 || got > 5 {
		t.Fatalf("瞬間 200 下應只排入幾下，實際 %d", got)
	}
	if logs.FilterMessageSnippet("攻擊頻率過高").Len() == 0 {
		t.Fatal("應留下攻擊日誌")
	}

	for range 100 {
		w := packet.NewWriterWithOpcode(packet.C_OPCODE_MOVE)
		w.WriteH(0)
		w.WriteH(0)
		w.WriteC(2) // 向東
		HandleMove(sess, packet.NewReader(w.RawBytes()), deps)
	}
	if p.X != 32100 {
		t.Fatalf("移動不可被丟棄，X=%d", p.X)
	}
	if logs.FilterMessageSnippet("移動頻率過高").Len() == 0 {
		t.Fatal("應留下移動日誌")
	}
}

func TestSpeedFactorAttackVersusMove(t *testing.T) {
	tests := []struct {
		name         string
		p            world.PlayerInfo
		attack, move float64
	}{
		{"一般", world.PlayerInfo{}, 1, 1},
		{"加速", world.PlayerInfo{MoveSpeed: 1}, 0.75, 0.75},
		{"緩速不計入", world.PlayerInfo{MoveSpeed: 2}, 1, 1},
		{"勇敢藥水", world.PlayerInfo{BraveSpeed: 1}, 0.75, 0.75},
		{"精靈餅乾", world.PlayerInfo{BraveSpeed: 3}, 0.87, 0.87},
		{"風之疾走只加快移動", world.PlayerInfo{BraveSpeed: 4}, 1, 0.75},
		{"超級加速", world.PlayerInfo{BraveSpeed: 5}, 0.375, 0.375},
	}
	for _, tt := range tests {
		if a, m := speedFactor(&tt.p, true), speedFactor(&tt.p, false); a != tt.attack || m != tt.move {
			t.Errorf("%s 攻擊 %v 移動 %v", tt.name, a, m)
		}
	}
	p := &world.PlayerInfo{ClassID: 999999}
	if a, m := attackInterval(p, nil), moveInterval(p, nil); a != fastestAttackMs*time.Millisecond || m != fastestMoveMs*time.Millisecond {
		t.Errorf("沒有資料時用最短時間：%v %v", a, m)
	}
}
