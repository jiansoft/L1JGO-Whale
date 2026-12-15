package system

// 防呆：目標或資料缺漏時，技能與戰鬥輔助函式必須安靜地略過，不可 panic，也不可動到任何狀態。

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

func TestSkillHelpersTolerateMissingTargets(t *testing.T) {
	w := newFullWorld(t)
	s := w.skill
	p := w.player(t, 1, "甲")
	npc := &world.NpcInfo{ID: 5001, MapID: 4, X: 33000, Y: 33000, HP: 10, MaxHP: 10}
	skill := &data.SkillInfo{SkillID: 87}

	for name, call := range map[string]func(){
		"盲目施放":       func() { s.applyCurseBlindEffect(nil, skill) },
		"盲目解除":       func() { s.removeCurseBlindEffect(nil) },
		"反向速度":       func() { s.handleOppositeMoveSpeedSkill(nil, 29) },
		"緩速阻擋":       func() { slowSkillTargetBlockedLikeYiwei(nil, 29) },
		"加速阻擋":       func() { hasteSkillTargetBlockedLikeYiwei(nil, 43) },
		"衝擊之暈":       func() { s.ApplyNpcShockStun(nil, p, skill, 1) },
		"衝擊之暈目標":     func() { s.ApplyNpcShockStun(npc, nil, skill, 1) },
		"範圍暈眩":       func() { s.ApplyNpcAreaShockStun(nil, []*world.PlayerInfo{p}) },
		"清除睡眠":       func() { s.clearShockStunSleepEffects(nil) },
		"清除魔法":       func() { s.clearShockStunEraseMagic(nil) },
		"NPC 清除睡眠":   func() { clearShockStunNpcSleepEffects(nil) },
		"NPC 清除魔法":   func() { clearShockStunNpcEraseMagic(nil) },
		"暈眩無效目標":     func() { s.shockStunInvalidTargetBeforeConsume(p, skill, 99999999) },
		"暈眩隱藏目標":     func() { shockStunHiddenNpcTargetBlocked(nil) },
		"暈眩拒絕目標":     func() { shockStunRejectedNpcTargetBeforeConsume(nil) },
		"暈眩機率":       func() { shockStunNpcProbabilityTargetFailure(nil) },
		"龍騎機率":       func() { calcDragonKnightDebuffProbability(nil, nil, skill) },
		"雷擊束縛":       func() { s.applyThunderGrabBind(nil, p) },
		"屠宰者玩家":      func() { s.executeFoeSlayerOnPlayer(p.Session, p, skill, nil, nil) },
		"屠宰者怪物":      func() { s.executeFoeSlayerOnNpc(p.Session, p, skill, nil, nil) },
		"屠宰者武器傷害":    func() { s.foeSlayerWeaponDamage(nil, "small") },
		"屠宰者追加":      func() { foeSlayerRandomBonus(nil) },
		"屠宰者暈眩":      func() { foeSlayerStunSuccess(nil) },
		"清除取消狀態":     func() { clearNpcCancellationState(nil) },
		"武器附魔":       func() { applySkillWeaponEnchant(nil, skill) },
		"防具附魔":       func() { applySkillArmorEnchant(nil, skill) },
		"方塊點燃免疫":     func() { playerCubeIgnitionImmune(nil) },
		"NPC 方塊點燃免疫": func() { npcCubeIgnitionImmune(nil) },
		"方塊地震免疫":     func() { playerCubeQuakeImmune(nil) },
		"NPC 方塊地震免疫": func() { npcCubeQuakeImmune(nil) },
		"雷電之刃":       func() { processLightningEdge(nil, nil, nil, w.deps) },
	} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s：缺少資料時不應 panic：%v", name, r)
				}
			}()
			call()
		}()
	}
	w.drain()
}

func TestCalculationHelpersTolerateMissingPlayers(t *testing.T) {
	w := newFullWorld(t)
	s := w.skill
	p := w.player(t, 1, "甲")
	skill := &data.SkillInfo{SkillID: 1, MpConsume: 5}

	for name, got := range map[string]int{
		"真實 SP": calcPlayerTrueSPLikeJava(nil),
		"SP":    calcPlayerSPLikeJava(nil),
		"力量":    calcPlayerBaseStrLikeJava(nil),
		"敏捷":    calcPlayerBaseDexLikeJava(nil),
		"智力":    calcPlayerBaseIntLikeJava(nil),
		"迴避":    int(calcPlayerErLikeYiwei(nil)),
		"MP 消耗": adjustedSkillMPConsume(nil, nil),
		"視野":    len(companionViewersAt(nil, 1, 1, 4, 0)) + len(s.clanSkillViewers(nil)),
	} {
		if got != 0 {
			t.Errorf("%s：缺少資料時應為 0，得到 %d", name, got)
		}
	}
	if calcMagicLevel(99, 0) < 0 || calcMagicLevel(3, -3) < 0 {
		t.Error("魔法等級不可為負")
	}
	for name, got := range map[string]bool{
		"道具穿戴": playerHasEquippedItem(nil, 1),
		"血盟目標": s.resolveClanSkillTarget(0, "") != nil,
		"同隊":   sameParty(w.deps.World, nil, p),
		"強化素材": findUnequippedByIDEnchant(world.NewInventory(), 1, 5) != nil,
		"王族光環": s.applyRoyalAuraSkill(nil, skill, nil),
	} {
		if got {
			t.Errorf("%s：缺少資料時不應成立", name)
		}
	}
	s.updateBraveAvatarAura()
	s.applyTrueTargetEffect(nil, p, skill, "")
	s.applyTrueTargetEffect(p, nil, skill, "")
}

// 血盟傳送：GM 不受限制、不可逃脫的地圖、目標在不允許的地圖。
func TestRunClanTeleportRules(t *testing.T) {
	w := newFullWorld(t)
	s := w.skill
	p := w.player(t, 1, "甲")
	target := w.player(t, 2, "乙")

	var blocked int16 = -1
	for id := int16(0); id < 20000 && blocked < 0; id++ {
		if mi := w.deps.MapData.GetInfo(id); mi != nil && !mi.Escapable {
			blocked = id
		}
	}
	p.AccessLevel = 200
	if !s.isEscapableForRunClan(p) {
		t.Fatal("GM 不受限制")
	}
	p.AccessLevel = 0
	if blocked >= 0 {
		p.MapID = blocked
		if s.isEscapableForRunClan(p) || s.runClanRejectMessage(p, target) != 647 || s.canRunClanTeleport(p, target) {
			t.Fatalf("地圖 %d 不可逃脫", blocked)
		}
	}
	p.MapID = 4
	target.MapID = 4
	if !s.canRunClanTeleport(p, target) {
		t.Fatal("一般地圖應可傳送")
	}
	target.MapID = 99
	if s.canRunClanTeleport(p, target) || s.runClanRejectMessage(p, target) != 1192 {
		t.Fatal("目標地圖不允許")
	}
	target.MapID = 4
	if s.runClanRejectMessage(p, target) != skillMsgCastFail {
		t.Fatal("其他原因回傳一般失敗訊息")
	}
}
