package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 射箭的人自己也要看到怪物的血條與倒下的動作；以前只送給旁邊的人，怪物死了還站在原地十秒。
func TestArcherSeesMonsterFall(t *testing.T) {
	const bowID, arrowID, mobID = 174, 40743, 45005
	w := newFullWorld(t)
	p := w.player(t, 1, "弓手")
	w.inField(t, p)
	p.Dex, p.Level = 35, 60
	bow := give(t, w.deps, p, bowID, 1)
	p.Equip.Set(world.SlotWeapon, bow)
	bow.Equipped = true
	p.CurrentWeapon = world.WeaponVisualID("bow")
	give(t, w.deps, p, arrowID, 500)
	mob := w.npc(t, mobID, p.X+3, p.Y)
	drainSkillTestPackets(p.Session)

	shots, attacks, meters, falls := 0, 0, 0, 0
	for ; !mob.Dead && shots < 300; shots++ {
		w.combat.processRangedAttack(p.SessionID, mob.ID)
		for _, pkt := range drainSkillTestPackets(p.Session) {
			r := packet.NewReader(pkt)
			switch pkt[0] {
			case packet.S_OPCODE_ATTACK:
				attacks++
			case packet.S_OPCODE_HP_METER:
				meters++
			case packet.S_OPCODE_ACTION:
				if r.ReadD() == mob.ID && r.ReadC() == actionDie {
					falls++
				}
			}
		}
	}
	if !mob.Dead {
		t.Fatal("射了很多箭還沒死")
	}
	if attacks != shots {
		t.Errorf("射了 %d 箭，自己收到 %d 次攻擊動作", shots, attacks)
	}
	if meters == 0 || falls != 1 {
		t.Errorf("自己收到 %d 次血條、%d 次倒下", meters, falls)
	}
}

// 木人怎麼打都不會倒，未滿 5 級的人每下拿到資料表上的經驗。
func TestScarecrowNeverFalls(t *testing.T) {
	const scarecrowID, energyBolt = 45003, 4
	w := newFullWorld(t)
	p := w.player(t, 1, "新手")
	w.inField(t, p)
	dummy := w.npc(t, scarecrowID, p.X+1, p.Y)
	for _, tt := range []struct {
		name  string
		level int16
		want  int32
	}{
		{"新手", 1, dummy.Exp},
		{"5 級以上", 5, 0},
	} {
		p.Level, p.Exp = tt.level, int32(w.deps.Scripting.ExpForLevel(int(tt.level)))
		before, heading := p.Exp, dummy.Heading
		dummy.HP = 0
		handleNpcDeath(dummy, p, []*world.PlayerInfo{p}, w.deps)
		if dummy.Dead || dummy.HP != dummy.MaxHP || dummy.Heading == heading {
			t.Errorf("%s：木人 死亡=%v 血=%d 面向=%d", tt.name, dummy.Dead, dummy.HP, dummy.Heading)
		}
		if got := p.Exp - before; got != tt.want {
			t.Errorf("%s：得到 %d 點經驗，應該是 %d", tt.name, got, tt.want)
		}
	}

	readyCaster(t, w, p, 3, []int32{energyBolt})
	p.Level = 4
	p.Exp = int32(w.deps.Scripting.ExpForLevel(4))
	before := p.Exp
	for range 5 { // 魔法可能沒打中
		p.SkillDelayUntil, p.MP = time.Time{}, p.MaxMP
		w.skill.QueueSkill(handler.SkillRequest{SessionID: p.SessionID, SkillID: energyBolt, TargetID: dummy.ID, TargetX: dummy.X, TargetY: dummy.Y})
		w.skill.Update(200 * time.Millisecond)
	}
	if dummy.Dead || p.Exp == before {
		t.Errorf("用魔法打木人：死亡=%v 經驗 %d → %d", dummy.Dead, before, p.Exp)
	}
}
