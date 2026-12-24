package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/net/packet"
)

// 設定 weather_enabled = false 或間隔為 0 時不自動變天、不通知玩家。
func TestWeatherDisabledKeepsWeather(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	ws := w.deps.World
	for _, cfg := range []config.WorldConfig{{WeatherInterval: 1}, {WeatherEnabled: true}} {
		ws.Weather = 99
		weather := NewWeatherSystem(ws, cfg)
		drainSkillTestPackets(p.Session)
		for range 5 {
			weather.Update(time.Second)
		}
		if ws.Weather != 99 || len(drainSkillTestPackets(p.Session)) != 0 {
			t.Errorf("%+v：不可自動變天", cfg)
		}
	}
}

// 升級時不先送 S_Exp（由完整狀態封包帶出新等級）；等級沒變時照送 S_Exp。
func TestLevelUpSkipsExpPacketLikeJava(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "升級")
	p.Level, p.Exp = 1, 0
	drainSkillTestPackets(p.Session)
	addExp(p, 1, w.deps)
	if p.Level != 1 || !hasOpcodePacket(drainSkillTestPackets(p.Session), packet.S_OPCODE_EXP) {
		t.Fatal("等級沒變要送 S_Exp")
	}
	addExp(p, 100000, w.deps)
	pk := drainSkillTestPackets(p.Session)
	if p.Level <= 1 {
		t.Fatal("要升級")
	}
	if hasOpcodePacket(pk, packet.S_OPCODE_EXP) {
		t.Fatal("升級時不可先送 S_Exp")
	}
	if !hasOpcodePacket(pk, packet.S_OPCODE_STATUS) {
		t.Fatal("升級要送完整狀態")
	}
}
