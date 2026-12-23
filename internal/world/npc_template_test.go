package world

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
)

func loadNpcs(t *testing.T) *data.NpcTable {
	t.Helper()
	npcs, err := data.LoadNpcTable("../../data/yaml/npc_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return npcs
}

// 正式資料補上的怪物屬性（l1j-tw npc.sql）要帶到遊戲中的怪物身上。
func TestNewNpcCopiesTemplate(t *testing.T) {
	npcs := loadNpcs(t)
	goblin := NewNpc(npcs.Get(45008), 100, 200, 4, 3, nil)
	if goblin.X != 100 || goblin.SpawnY != 200 || goblin.SpawnMapID != 4 || goblin.Heading != 3 || goblin.ID == 0 {
		t.Errorf("位置不對 %+v", goblin)
	}
	if goblin.WeakAttr != 2 || goblin.HP != goblin.MaxHP || goblin.HP <= 0 || goblin.HitBonus != 0 {
		t.Errorf("哥布林怕火、滿血、沒有加成 %+v", goblin)
	}
	counts := map[string]int{}
	for id := range int32(100_000) {
		tmpl := npcs.Get(id)
		if tmpl == nil {
			continue
		}
		n := NewNpc(tmpl, 1, 1, 4, 0, nil)
		for name, on := range map[string]bool{
			"回血": n.HPRegen.Amount > 0 && n.HPRegen.Interval > 0, "回魔": n.MPRegen.Amount > 0 && n.MPRegen.Interval > 0,
			"減免": n.DamageReduction > 0, "弱點": n.WeakAttr != 0, "不可復活": n.CantResurrect, "免疫消除": n.EraseImmune,
			"惡魔": n.UndeadType == data.UndeadDemon, "不死免疫起死回生": n.UndeadType == data.UndeadBoss && !n.TurnUndeadable,
		} {
			if on {
				counts[name]++
			}
		}
	}
	for name, atLeast := range map[string]int{"回血": 516, "回魔": 352, "減免": 89, "弱點": 1119, "不可復活": 157, "免疫消除": 463, "惡魔": 100, "不死免疫起死回生": 80} {
		if counts[name] < atLeast {
			t.Errorf("%s 只有 %d 隻，至少要 %d", name, counts[name], atLeast)
		}
	}
}

func TestNewNpcSpeedsFollowSprite(t *testing.T) {
	sprs, err := data.LoadSprTable("../../data/yaml/spr_action.yaml")
	if err != nil {
		t.Fatal(err)
	}
	tmpl := *loadNpcs(t).Get(45008)
	tmpl.AtkSpeed, tmpl.PassiveSpeed = 1, 1
	n := NewNpc(&tmpl, 1, 1, 4, 0, sprs)
	if n.AtkSpeed == 1 || n.MoveSpeed == 1 {
		t.Errorf("速度應以外型動畫為準，攻擊 %d 移動 %d", n.AtkSpeed, n.MoveSpeed)
	}
	tmpl.AtkSpeed, tmpl.PassiveSpeed = 0, 0
	if n = NewNpc(&tmpl, 1, 1, 4, 0, sprs); n.AtkSpeed != 0 || n.MoveSpeed != 0 {
		t.Errorf("不會動的 NPC 變成會動，攻擊 %d 移動 %d", n.AtkSpeed, n.MoveSpeed)
	}
}

// 等級有範圍的怪物：抽到最低級與模板相同，抽到最高級所有數值都到上限。
func TestRollStatsScalesWithLevel(t *testing.T) {
	tmpl := loadNpcs(t).Get(45549) // 閃電球 7～50 級
	seen := map[int16]bool{}
	for range 2000 {
		n := NewNpc(tmpl, 1, 1, 303, 0, nil)
		seen[n.Level] = true
		gained := n.Level - 7
		if n.Level < 7 || n.Level > 50 {
			t.Fatalf("等級 %d 超出範圍", n.Level)
		}
		if n.HP != n.MaxHP || n.MaxHP < 90 || n.MaxHP > 600 || n.AC > -7 || n.AC < -45 || n.Lawful > -10 || n.Lawful < -65 {
			t.Fatalf("數值超出範圍 %+v", n)
		}
		if n.STR != 16+gained || n.HitBonus != gained*2 || n.DmgBonus != gained*2 || n.Exp != int32(n.Level)*int32(n.Level)+1 {
			t.Fatalf("加成與等級不符 %+v", n)
		}
		if gained == 0 && (n.MaxHP != 90 || n.AC != -7 || n.MaxMP != 22) {
			t.Fatalf("最低級應等於模板 %+v", n)
		}
		if n.Level == 50 && (n.MaxHP != 600 || n.AC != -45 || n.MaxMP != 150 || n.Lawful != -65) {
			t.Fatalf("最高級應到上限 %+v", n)
		}
	}
	if len(seen) < 40 {
		t.Errorf("2000 次只抽到 %d 種等級", len(seen))
	}
	strong := NewNpc(&data.NpcTemplate{Level: 1, RandomLevel: 2, STR: 127}, 1, 1, 4, 0, nil)
	if strong.STR != 127 {
		t.Errorf("能力值上限 127，得到 %d", strong.STR)
	}
}

func TestTickRegen(t *testing.T) {
	tmpl := &data.NpcTemplate{HP: 100, MP: 50, HPR: 30, HPRInterval: 1000, MPR: 5, MPRInterval: 300}
	n := NewNpc(tmpl, 1, 1, 4, 0, nil)
	ticks := func(count int) {
		for range count {
			n.TickRegen()
		}
	}
	ticks(20) // 滿血時不累積時間
	n.HP, n.MP = 50, 40
	if ticks(1); n.HP != 50 || n.MP != 40 {
		t.Fatalf("還沒到時間就回復 HP=%d MP=%d", n.HP, n.MP)
	}
	if ticks(1); n.MP != 45 { // 300 毫秒進位成 2 個 tick
		t.Fatalf("MP=%d，應為 45", n.MP)
	}
	if ticks(3); n.HP != 80 {
		t.Fatalf("HP=%d，應為 80", n.HP)
	}
	if ticks(5); n.HP != 100 || n.MP != 50 {
		t.Fatalf("應回滿且不超過上限 HP=%d MP=%d", n.HP, n.MP)
	}
	n.HP, n.Dead = 0, true
	if ticks(10); n.HP != 0 {
		t.Fatal("死掉的怪物不應回血")
	}
	still := NewNpc(&data.NpcTemplate{HP: 10}, 1, 1, 4, 0, nil)
	still.HP = 1
	if still.TickRegen(); still.HP != 1 {
		t.Fatal("沒有回復能力的怪物不應回血")
	}
}

func TestStrongerAtNight(t *testing.T) {
	for kind, want := range map[int16]bool{data.UndeadNone: false, data.UndeadNormal: true, data.UndeadDemon: false, data.UndeadBoss: true, data.UndeadNoWeakness: true, data.UndeadSilverOnly: false} {
		if got := (&NpcInfo{UndeadType: kind}).StrongerAtNight(); got != want {
			t.Errorf("種類 %d：%v", kind, got)
		}
	}
}
