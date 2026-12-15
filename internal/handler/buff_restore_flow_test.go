package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
)

// 登入時還原存檔的 buff：過期的略過，加速、勇敢、智慧藥水與變身的狀態都要回來。
func TestEnterWorldRestoresSavedBuffs(t *testing.T) {
	deps := accountDeps(t)
	deps.Config.Character.AutoCreateAccounts = true
	deps.BuffIcons = must[*data.BuffIconTable](t)(data.LoadBuffIconTable("../../data/yaml/buff_icon_map.yaml"))
	sess := login(t, deps, 1, "buffer", "secret-1")
	createHero(t, deps, sess, "藥師")
	ch := must[*persist.CharacterRow](t)(deps.CharRepo.LoadByName(t.Context(), "藥師"))
	rows := []persist.BuffRow{
		{CharID: ch.ID, SkillID: handler.SkillStatusHaste, RemainingTime: 100, SetMoveSpeed: 1},
		{CharID: ch.ID, SkillID: handler.SkillStatusBrave, RemainingTime: 100, SetBraveSpeed: 1},
		{CharID: ch.ID, SkillID: handler.SkillStatusWisdomPotion, RemainingTime: 100, DeltaSP: 2},
		{CharID: ch.ID, SkillID: handler.SkillShapeChange, RemainingTime: 100, PolyID: 240},
		{CharID: ch.ID, SkillID: 42, RemainingTime: 100, DeltaStr: 5},
		{CharID: ch.ID, SkillID: 26, RemainingTime: 0, DeltaDex: 5},
	}
	if err := deps.BuffRepo.SaveBuffs(t.Context(), ch.ID, rows); err != nil {
		t.Fatal(err)
	}
	handler.HandleEnterWorld(sess, request("藥師"), deps)
	drain(sess)
	p := deps.World.GetBySession(sess.ID)
	if p == nil {
		t.Fatal("進入世界失敗")
	}
	if p.MoveSpeed != 1 || p.HasteTicks != 500 || p.BraveSpeed != 1 || p.WisdomSP != 2 || p.PolyID != 240 || p.TempCharGfx != 240 {
		t.Errorf("速度=%d/%d 勇敢=%d 智慧=%d 變身=%d", p.MoveSpeed, p.HasteTicks, p.BraveSpeed, p.WisdomSP, p.PolyID)
	}
	if !p.HasBuff(42) || p.HasBuff(26) || p.Str != ch.Str+5 {
		t.Errorf("體魄強健=%v 過期=%v 力量=%d（基礎 %d）", p.HasBuff(42), p.HasBuff(26), p.Str, ch.Str)
	}
}
