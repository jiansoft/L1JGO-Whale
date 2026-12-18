package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 隱身術生效時：名單外的技能（例如光箭 4）不施放、不扣 MP，也不解除隱身；
// 名單內的技能（初級治癒術 1）照常施放，隱身保留（Java CAST_WITH_INVIS）。
func TestCastWhileInvisibleLikeJava(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "隱身")
	w.inField(t, p)
	p.Level, p.Intel, p.Wis = 50, 18, 18
	p.HP, p.MaxHP, p.MP, p.MaxMP = 50, 100, 500, 500
	p.KnownSpells = []int32{1, 4}
	p.AddBuff(&world.ActiveBuff{SkillID: 60, TicksLeft: 1000, SetInvisible: true})
	p.Invisible = true
	mob := w.npc(t, 45005, p.X+1, p.Y)

	w.skill.processSkill(handler.SkillRequest{SessionID: p.SessionID, SkillID: 4, TargetID: mob.ID})
	w.drain()
	if p.MP != 500 || !p.Invisible || !p.HasBuff(60) {
		t.Fatalf("名單外的技能不可施放、不可解除隱身：MP=%d 隱身=%v", p.MP, p.Invisible)
	}

	w.skill.processSkill(handler.SkillRequest{SessionID: p.SessionID, SkillID: 1, TargetID: p.CharID})
	w.drain()
	if p.MP == 500 || !p.HasBuff(60) {
		t.Fatalf("名單內的技能要施放且保留隱身：MP=%d 隱身=%v", p.MP, p.HasBuff(60))
	}
	if !castWithInvisLikeJava[219] || castWithInvisLikeJava[4] {
		t.Fatal("名單內容錯誤")
	}
}
