package system

import (
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// WeatherSystem checks for game-hour changes and randomizes weather on each
// new hour. Broadcasts S_WEATHER to all online players. Phase 3 (PostUpdate).
type WeatherSystem struct {
	world   *world.State
	enabled bool
}

// NewWeatherSystem 建立天氣系統。enabled 對應設定檔 weather_enabled：關閉時不自動變天，
// 維持晴天或 GM 設定的天氣（Java 預設不自動變天）。
func NewWeatherSystem(ws *world.State, enabled bool) *WeatherSystem {
	return &WeatherSystem{world: ws, enabled: enabled}
}

func (s *WeatherSystem) Phase() coresys.Phase { return coresys.PhasePostUpdate }

func (s *WeatherSystem) Update(_ time.Duration) {
	if !s.enabled {
		return
	}
	gt := world.GameTimeNow()
	curHour := gt.Hour()
	if s.world.LastHour < 0 {
		// First tick — initialize without broadcast
		s.world.LastHour = curHour
		s.world.RandomizeWeather()
		return
	}
	if curHour != s.world.LastHour {
		s.world.LastHour = curHour
		s.world.RandomizeWeather()
		weather := s.world.Weather
		s.world.AllPlayers(func(p *world.PlayerInfo) {
			w := packet.NewWriterWithOpcode(packet.S_OPCODE_WEATHER)
			w.WriteC(weather)
			p.Session.Send(w.Bytes())
		})
	}
}
