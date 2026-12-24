package system

import (
	"time"

	"github.com/l1jgo/server/internal/config"
	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// WeatherSystem 每隔一段時間隨機變換天氣，並通知所有在線玩家。Phase 3（PostUpdate）。
type WeatherSystem struct {
	world    *world.State
	interval int // 每隔幾個 tick 變一次，0 = 不自動變天
	left     int // 還有幾個 tick 要變
}

// NewWeatherSystem 建立天氣系統。設定檔關閉 weather_enabled 或間隔為 0 時不自動變天，
// 維持晴天或 GM 設定的天氣（Java 預設不自動變天）。
func NewWeatherSystem(ws *world.State, cfg config.WorldConfig) *WeatherSystem {
	s := &WeatherSystem{world: ws}
	if cfg.WeatherEnabled && cfg.WeatherInterval > 0 {
		s.interval, s.left = cfg.WeatherInterval, cfg.WeatherInterval
		ws.RandomizeWeather()
	}
	return s
}

func (s *WeatherSystem) Phase() coresys.Phase { return coresys.PhasePostUpdate }

func (s *WeatherSystem) Update(_ time.Duration) {
	if s.interval == 0 {
		return
	}
	if s.left--; s.left > 0 {
		return
	}
	s.left = s.interval
	s.world.RandomizeWeather()
	s.world.AllPlayers(func(p *world.PlayerInfo) {
		handler.SendWeather(p.Session, s.world.Weather)
	})
}
