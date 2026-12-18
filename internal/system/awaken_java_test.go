package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 龍騎士覺醒照 Java L1Awake：不限時、變身 6894、每 4 秒扣 8 MP，MP 不足或再次施放就解除。
func TestDragonKnightAwakenLikeJava(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "龍騎")
	w.inField(t, p)
	p.ClassType = 5
	p.KnownSpells = []int32{awakenAntharas, awakenFafurion, awakenValakas, magmaBreathSkill, 181}
	cast := func(id int32) {
		t.Helper()
		p.SkillDelayUntil = time.Time{}
		w.skill.processSkill(handler.SkillRequest{SessionID: p.SessionID, SkillID: id, TargetID: p.CharID})
		w.drain()
	}
	give(t, w.deps, p, 49157, 10) // 覺醒材料
	maxHP, ac := p.MaxHP, p.AC

	cast(awakenAntharas)
	if awakeSkillID(p) != awakenAntharas || p.MaxHP != maxHP+127 || p.AC != ac-12 || p.TempCharGfx != awakenPolyID {
		t.Fatalf("安塔瑞斯覺醒 HP=%d AC=%d gfx=%d", p.MaxHP, p.AC, p.TempCharGfx)
	}
	// 覺醒中不能施放其他技能，也不能換別的覺醒
	mp := p.MP
	cast(181)
	cast(awakenValakas)
	if p.MP != mp || awakeSkillID(p) != awakenAntharas {
		t.Fatalf("安塔瑞斯覺醒中不可施放其他技能 MP=%d→%d", mp, p.MP)
	}
	// 每 4 秒（20 tick）扣 8 MP，沒有時間限制
	p.MP = 20
	for range 40 {
		w.skill.tickPlayerBuffs(p)
	}
	if p.MP != 4 || awakeSkillID(p) != awakenAntharas {
		t.Fatalf("兩次扣 MP 後剩 %d", p.MP)
	}
	// 死亡時不扣
	p.Dead = true
	for range 20 {
		w.skill.tickPlayerBuffs(p)
	}
	p.Dead = false
	if p.MP != 4 {
		t.Fatalf("死亡時不扣 MP，剩 %d", p.MP)
	}
	// MP 不足：歸零並解除覺醒、還原能力值與外觀
	for range 20 {
		w.skill.tickPlayerBuffs(p)
	}
	if p.MP != 0 || awakeSkillID(p) != 0 || p.MaxHP != maxHP || p.AC != ac || p.TempCharGfx != 0 {
		t.Fatalf("MP 不足要解除 MP=%d HP=%d AC=%d gfx=%d", p.MP, p.MaxHP, p.AC, p.TempCharGfx)
	}

	// 瓦拉卡斯覺醒：六項 +5，可以施放岩漿噴吐；再次施放解除
	p.MP = 500
	// 已經變身時，覺醒會先清掉變形術計時器
	p.AddBuff(&world.ActiveBuff{SkillID: handler.SkillShapeChange, TicksLeft: 1000})
	p.TempCharGfx, p.PolyID = 29, 29
	str := p.Str
	cast(awakenValakas)
	if p.HasBuff(handler.SkillShapeChange) || p.TempCharGfx != awakenPolyID {
		t.Fatalf("覺醒要取代原本的變身 gfx=%d", p.TempCharGfx)
	}
	if p.Str != str+5 || p.Wis != 23 || awakeSkillID(p) != awakenValakas {
		t.Fatalf("瓦拉卡斯覺醒 STR=%d", p.Str)
	}
	if awakenBlocksSkill(p, magmaBreathSkill) || !awakenBlocksSkill(p, 181) {
		t.Fatal("瓦拉卡斯覺醒可用龍息，不可用其他技能")
	}
	cast(awakenValakas)
	if awakeSkillID(p) != 0 || p.Str != str || p.TempCharGfx != 0 {
		t.Fatalf("再次施放要解除 STR=%d gfx=%d", p.Str, p.TempCharGfx)
	}

	// 法利昂覺醒：MR、四屬性 +30；死亡時解除不送外觀
	mr, fire := p.MR, p.FireRes
	cast(awakenFafurion)
	if p.MR != mr+30 || p.FireRes != fire+30 {
		t.Fatalf("法利昂覺醒 MR=%d 火=%d", p.MR, p.FireRes)
	}
	p.Dead = true
	w.skill.removeBuffAndRevert(p, awakenFafurion)
	if p.MR != mr || p.TempCharGfx != 0 {
		t.Fatal("死亡解除要還原")
	}
	p.Dead = false
	var none world.PlayerInfo
	w.skill.undoAwakenPoly(&none) // 未變身不動作
}
