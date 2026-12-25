package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func poisonedNpc(ws *world.State) *world.NpcInfo {
	npc := &world.NpcInfo{ID: 700, NpcID: 45005, Impl: "L1Monster", X: 100, Y: 100, MapID: 4, HP: 50, MaxHP: 100, PoisonDmgAmt: 10, PoisonAttackerSID: 77}
	npc.AddDebuff(11, 1000)
	ws.AddNpc(npc)
	return npc
}

// 法術中毒：每 15 tick 扣一次毒傷，累加施毒者的仇恨，且不會把怪物毒死。
func TestNpcPoisonTicksEveryThreeSecondsAndNeverKills(t *testing.T) {
	ws := world.NewState()
	deps := &handler.Deps{World: ws, Log: zap.NewNop()}
	npc := poisonedNpc(ws)

	for range 14 {
		tickNpcPoison(npc, ws, deps)
	}
	if npc.HP != 50 {
		t.Fatalf("14 tick 內不扣血：HP=%d", npc.HP)
	}
	tickNpcPoison(npc, ws, deps)
	if npc.HP != 40 || npc.PoisonDmgTimer != 0 {
		t.Fatalf("第 15 tick 扣毒傷：HP=%d 計時=%d", npc.HP, npc.PoisonDmgTimer)
	}
	if npc.HateList[77] != 160 {
		t.Fatalf("施毒者仇恨 %d，每 tick 累加毒傷共 150，第一個動手多 10", npc.HateList[77])
	}

	npc.HP = 5
	for range 15 {
		tickNpcPoison(npc, ws, deps)
	}
	if npc.HP != 1 || npc.Dead {
		t.Fatalf("毒傷最多讓 HP 剩 1：HP=%d", npc.HP)
	}
}

func TestNpcPoisonClearedWhenCurseExpires(t *testing.T) {
	ws := world.NewState()
	deps := &handler.Deps{World: ws, Log: zap.NewNop()}
	npc := poisonedNpc(ws)
	npc.RemoveDebuff(11)
	tickNpcPoison(npc, ws, deps)
	if npc.PoisonDmgAmt != 0 || npc.PoisonDmgTimer != 0 || npc.PoisonAttackerSID != 0 {
		t.Fatalf("毒咒到期要清除中毒：%+v", npc)
	}

	frozen := poisonedNpc(ws)
	frozen.ID = 701
	frozen.Paralyzed = true
	frozen.RemoveDebuff(11)
	tickNpcPoison(frozen, ws, deps) // 仍被凍結：改發灰色色調，不可 panic
	if frozen.PoisonDmgAmt != 0 {
		t.Fatal("凍結中的怪物毒咒到期也要清除中毒")
	}

	// 沒有中毒或已死亡：什麼都不做
	healthy := &world.NpcInfo{ID: 702, HP: 10, MaxHP: 10}
	tickNpcPoison(healthy, ws, deps)
	dead := poisonedNpc(ws)
	dead.Dead = true
	dead.HP = 9
	tickNpcPoison(dead, ws, deps)
	if healthy.HP != 10 || dead.HP != 9 {
		t.Fatal("無毒或死亡的怪物不扣血")
	}
}

// 負面狀態到期時還原行動旗標。
func TestNpcDebuffExpiryRestoresActionFlags(t *testing.T) {
	ws := world.NewState()
	npc := &world.NpcInfo{ID: 703, X: 100, Y: 100, MapID: 4, Paralyzed: true, Sleeped: true, PoisonDmgAmt: 8, PoisonDmgTimer: 3}
	ws.AddNpc(npc)

	removeNpcDebuffEffect(npc, 4001, ws) // 木乃伊詛咒第二階段到期
	if npc.Paralyzed {
		t.Fatal("木乃伊詛咒到期要解除麻痺")
	}
	npc.Paralyzed = true
	removeNpcDebuffEffect(npc, cubeStatusQuakeEnemy, ws)
	if npc.Paralyzed {
		t.Fatal("地裂束縛到期要解除麻痺")
	}
	removeNpcDebuffEffect(npc, 62, ws)
	if npc.Sleeped {
		t.Fatal("沉睡之霧到期要醒來")
	}
	npc.Sleeped = true
	removeNpcDebuffEffect(npc, 103, ws)
	if npc.Sleeped {
		t.Fatal("暗黑盲咒到期要醒來")
	}
	removeNpcDebuffEffect(npc, 20, ws) // 致盲不影響旗標
	removeNpcDebuffEffect(npc, 29, ws) // 緩速到期不需處理
	removeNpcDebuffEffect(npc, 11, ws)
	if npc.PoisonDmgAmt != 0 || npc.PoisonDmgTimer != 0 {
		t.Fatalf("毒咒到期清除中毒：%d/%d", npc.PoisonDmgAmt, npc.PoisonDmgTimer)
	}
}
