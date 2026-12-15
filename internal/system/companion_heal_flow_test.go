package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 治療術與返生術可對自己的寵物、召喚獸生效，別人的不行。
func TestHealAndResurrectCompanions(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	other := w.player(t, 2, "乙")
	w.inField(t, p)
	ws := w.deps.World
	readyCaster(t, w, p, 3, []int32{1, 19, 35, 61, 75})
	cast := func(skillID, target int32) {
		p.SkillDelayUntil, p.MP = time.Time{}, p.MaxMP
		w.skill.QueueSkill(handler.SkillRequest{SessionID: p.SessionID, SkillID: skillID, TargetID: target})
		w.skill.Update(200 * time.Millisecond)
		w.drain()
	}
	newPet := func(owner int32) *world.PetInfo {
		pet := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: owner, NpcID: 45313, Level: 30,
			HP: 10, MaxHP: 400, X: p.X + 1, Y: p.Y, MapID: p.MapID}
		ws.AddPet(pet)
		return pet
	}

	mine, theirs := newPet(p.CharID), newPet(other.CharID)
	cast(1, mine.ID)
	cast(1, theirs.ID)
	if mine.HP <= 10 || theirs.HP != 10 {
		t.Errorf("治療：自己的寵物 HP=%d 別人的寵物 HP=%d", mine.HP, theirs.HP)
	}

	sum := &world.SummonInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, NpcID: 45005, Level: 30,
		HP: 10, MaxHP: 300, X: p.X - 1, Y: p.Y, MapID: p.MapID}
	ws.AddSummon(sum)
	cast(19, sum.ID)
	if sum.HP <= 10 {
		t.Errorf("召喚獸應被治療：HP=%d", sum.HP)
	}
	// 太遠不治療
	far := &world.SummonInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, NpcID: 45005, Level: 30,
		HP: 10, MaxHP: 300, X: p.X + 30, Y: p.Y, MapID: p.MapID}
	ws.AddSummon(far)
	cast(19, far.ID)
	if far.HP != 10 {
		t.Errorf("超過距離不應治療：HP=%d", far.HP)
	}

	for _, c := range []struct {
		skill int32
		want  int32
	}{{61, 100}, {75, 100}} { // Java 對寵物兩種返生術都只回 1/4 HP
		mine.Dead, mine.HP = true, 0
		cast(c.skill, mine.ID)
		if mine.Dead || mine.HP != c.want {
			t.Errorf("技能 %d 復活寵物：死亡=%v HP=%d 狀態=%d", c.skill, mine.Dead, mine.HP, mine.Status)
		}
	}
	// 活著的寵物不能用返生術；死掉的寵物不能用治療術
	cast(61, mine.ID)
	mine.Dead, mine.HP = true, 0
	cast(1, mine.ID)
	if !mine.Dead || mine.HP != 0 {
		t.Error("死亡寵物不應被治療術救回")
	}
}
