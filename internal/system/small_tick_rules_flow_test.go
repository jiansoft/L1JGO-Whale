package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 每 tick 運作的小系統：回血回魔、延遲傳送、隊伍座標、製作清單，以及釣魚結束與血盟治療。
func TestTickSystems(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	ws := w.deps.World

	regen := NewRegenSystem(ws, w.deps.Scripting, w.deps.Houses, w.deps.Config)
	p.HP, p.MaxHP, p.MP, p.MaxMP, p.Level, p.Food = 1, 500, 0, 500, 50, 100
	for range 400 {
		regen.Update(0)
	}
	if p.HP <= 1 || p.MP <= 0 {
		t.Errorf("應回血回魔：HP=%d MP=%d", p.HP, p.MP)
	}
	regen.isInHouse(p)

	tp := NewScrollTeleportSystem(ws, w.deps)
	p.ScrollTPTick, p.ScrollTPX, p.ScrollTPY, p.ScrollTPMap = 2, p.X+3, p.Y, p.MapID
	want := p.ScrollTPX
	tp.Update(0)
	if p.X == want {
		t.Error("時間未到不應傳送")
	}
	tp.Update(0)
	tp.Update(0)
	if p.X != want {
		t.Errorf("延遲傳送後 X=%d，應為 %d", p.X, want)
	}

	party := NewPartyRefreshSystem(ws, w.deps, 2)
	p.PartyID = 9
	party.Update(0)
	party.Update(0)

	craft := NewCraftTradeSystem(ws, w.deps)
	p.CraftTradeTick = 1
	craft.Update(0)
	craft.Update(0)
	if p.CraftTradeTick != 0 {
		t.Error("製作清單計時應歸零")
	}

	fishing := NewFishingSystem(w.deps)
	p.Fishing, p.FishX = true, 10
	fishing.StopFishing(p, true)
	if p.Fishing || p.FishX != -1 {
		t.Error("應停止釣魚")
	}

	clan := NewClanSystem(w.deps)
	p.HP, p.MaxHP, p.Food = 10, 50, 80
	clan.HealMember(p.Session, p, 100)
	if p.HP != 50 || p.Food != 0 {
		t.Errorf("治療後 HP=%d 飽食=%d", p.HP, p.Food)
	}
	clan.DownloadEmblem(p.Session, 0)
	clan.DownloadEmblem(p.Session, 987654321) // 沒有這個盟徽檔案

	p.AddBuff(&world.ActiveBuff{SkillID: 43, TicksLeft: 100, SetMoveSpeed: 1})
	p.MoveSpeed = 1
	w.skill.cancelSpeedBuffs(p, 1)
	if p.HasBuff(43) {
		t.Error("同類加速應被取消")
	}
	sleeper := w.player(t, 2, "乙")
	sleeper.Sleeped = true
	sleeper.AddBuff(&world.ActiveBuff{SkillID: 66, TicksLeft: 100, SetSleeped: true})
	breakPlayerSleepBySkill(sleeper)
	if sleeper.Sleeped {
		t.Error("受擊應解除沉睡")
	}
	w.drain()
}
