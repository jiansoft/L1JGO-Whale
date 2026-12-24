package system

import (
	"time"

	"github.com/l1jgo/server/internal/config"
	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// AnnounceSystem 每隔一段時間在全服播放一則公告，照順序輪流（Java AnnouncementsCycle）。
type AnnounceSystem struct {
	world    *world.State
	lines    []string
	interval time.Duration
	elapsed  time.Duration
	next     int
}

func NewAnnounceSystem(ws *world.State, cfg config.AnnouncementConfig) *AnnounceSystem {
	return &AnnounceSystem{
		world:    ws,
		lines:    cfg.Cycle,
		interval: time.Duration(cfg.CycleMinutes) * time.Minute,
	}
}

func (s *AnnounceSystem) Phase() coresys.Phase { return coresys.PhaseUpdate }

func (s *AnnounceSystem) Update(dt time.Duration) {
	if len(s.lines) == 0 || s.interval <= 0 {
		return
	}
	s.elapsed += dt
	if s.elapsed < s.interval {
		return
	}
	s.elapsed -= s.interval
	line := s.lines[s.next]
	s.next = (s.next + 1) % len(s.lines)
	s.world.AllPlayers(func(p *world.PlayerInfo) {
		handler.SendSystemMessage(p.Session, line)
	})
}
