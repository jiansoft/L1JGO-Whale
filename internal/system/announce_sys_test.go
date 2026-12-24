package system

import (
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/config"
	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 公告照順序輪流播放；沒有內容或間隔是 0 時不播放。
func TestAnnounceCycle(t *testing.T) {
	const tick = 200 * time.Millisecond
	run := func(cfg config.AnnouncementConfig, elapsed time.Duration) (heard []string) {
		w := newFullWorld(t)
		p := w.player(t, 1, "甲")
		drainSkillTestPackets(p.Session)
		s := NewAnnounceSystem(w.deps.World, cfg)
		for range elapsed / tick {
			s.Update(tick)
			for _, b := range drainSkillTestPackets(p.Session) {
				for _, line := range cfg.Cycle {
					if b[0] == packet.S_OPCODE_MESSAGE && slices.Equal(b[2:2+len(packet.EncodeString(line))], packet.EncodeString(line)) {
						heard = append(heard, line)
					}
				}
			}
		}
		return heard
	}

	lines := []string{"第一則", "第二則"}
	if got := run(config.AnnouncementConfig{Cycle: lines, CycleMinutes: 1}, 3*time.Minute); !slices.Equal(got, []string{"第一則", "第二則", "第一則"}) {
		t.Errorf("三分鐘內聽到 %v", got)
	}
	if got := run(config.AnnouncementConfig{Cycle: lines, CycleMinutes: 1}, time.Minute-tick); got != nil {
		t.Errorf("時間還沒到不該播放：%v", got)
	}
	for name, cfg := range map[string]config.AnnouncementConfig{
		"間隔 0": {Cycle: lines},
		"沒有內容": {CycleMinutes: 1},
	} {
		if got := run(cfg, 2*time.Minute); got != nil {
			t.Errorf("%s：不該播放 %v", name, got)
		}
	}
	if NewAnnounceSystem(world.NewState(), config.AnnouncementConfig{}).Phase() != coresys.PhaseUpdate {
		t.Error("公告應在更新階段執行")
	}
}
