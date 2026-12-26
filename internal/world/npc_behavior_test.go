package world

import (
	"reflect"
	"testing"

	"github.com/l1jgo/server/internal/data"
)

// 正式資料的行為欄位（l1j-tw npc.sql）要帶到遊戲中的怪物身上。
func TestNewNpcCopiesBehavior(t *testing.T) {
	npcs := loadNpcs(t)
	counts := map[string]int{}
	for id := range int32(100_000) {
		tmpl := npcs.Get(id)
		if tmpl == nil {
			continue
		}
		b := NewNpc(tmpl, 1, 1, 4, 0, nil).Behavior
		for name, on := range map[string]bool{
			"打變身玩家": b.AttacksPoly, "看得到隱身": b.SeesInvisible, "打特定職業": len(b.AttacksGfx) > 0, "變身": b.TransformID > 0,
			"撿道具": b.PicksUpItems, "消化": b.DigestTicks > 0, "瞬移": b.Teleports, "變形怪": b.Mimics, "二段加速": b.Brave, "陣營": b.Karma != 0,
		} {
			if on {
				counts[name]++
			}
		}
	}
	for name, atLeast := range map[string]int{"打變身玩家": 1018, "看得到隱身": 868, "打特定職業": 10, "變身": 62, "撿道具": 60, "消化": 5, "瞬移": 8, "變形怪": 4, "二段加速": 12, "陣營": 1} {
		if counts[name] < atLeast {
			t.Errorf("%s 只有 %d 隻，至少要 %d", name, counts[name], atLeast)
		}
	}
}

func TestApplyTemplateKeepsPlace(t *testing.T) {
	npcs := loadNpcs(t)
	n := NewNpc(npcs.Get(45752), 10, 20, 4, 3, nil) // 炎魔
	n.X, n.ShowID, n.HP = 15, 7, 0
	n.HateList = map[uint64]int32{1: 100}
	id := n.ID
	n.ApplyTemplate(npcs.Get(45753), nil)
	if n.NpcID != 45753 || n.BornNpcID != 45752 || n.HP != n.MaxHP || n.HP == 0 {
		t.Errorf("沒有換成新的怪物 %+v", n)
	}
	if n.ID != id || n.X != 15 || n.SpawnX != 10 || n.ShowID != 7 || n.HateList[1] != 100 || n.Behavior.TransformID != 0 {
		t.Errorf("位置、編號、仇恨要保留 %+v", n)
	}
}

func TestTickDigest(t *testing.T) {
	quick, slow, keep := &GroundItem{ID: 1}, &GroundItem{ID: 2}, &GroundItem{ID: 3}
	n := &NpcInfo{Held: []HeldItem{{quick, 1}, {keep, 0}, {slow, 3}}}
	var gone []int32
	for range 5 {
		for _, item := range n.TickDigest() {
			gone = append(gone, item.ID)
		}
	}
	if len(gone) != 2 || gone[0] != 1 || gone[1] != 2 || len(n.Held) != 1 || n.Held[0].Item != keep {
		t.Errorf("消化順序 %v，剩下 %+v", gone, n.Held)
	}
}

func TestPacify(t *testing.T) {
	n := &NpcInfo{Agro: true, Family: "orc", AgroFamily: 1, Behavior: NpcBehavior{TransformID: 5}}
	if n.Pacify(); n.Agro || !n.Docile || n.Family != "" || n.AgroFamily != 0 || n.Behavior.TransformID != 0 {
		t.Errorf("%+v", n)
	}
}

func TestMimicAndRestoreLook(t *testing.T) {
	spr, err := data.LoadSprTable("../../data/yaml/spr_action.yaml")
	if err != nil {
		t.Fatal(err)
	}
	tmpl := loadNpcs(t).Get(45189) // 變形怪
	n := NewNpc(tmpl, 1, 1, 4, 0, spr)
	atk, move := n.AtkSpeed, n.MoveSpeed
	n.Mimic("甲", 61, data.ActSwordWalk, spr)
	if !n.Mimicking || n.NameID != "甲" || n.Name != tmpl.Name || n.GfxID != 61 || NpcActionStatus(n) != data.ActSwordWalk {
		t.Errorf("沒有變成玩家的樣子 %+v", n)
	}
	if int(n.MoveSpeed) != spr.GetMoveSpeed(61, data.ActSwordWalk) || int(n.AtkSpeed) != spr.GetAttackSpeed(61, data.ActSwordAttack) {
		t.Errorf("速度要跟著外型：%d／%d", n.AtkSpeed, n.MoveSpeed)
	}
	n.RestoreLook(tmpl, spr)
	if n.Mimicking || n.NameID != tmpl.NameID || n.GfxID != tmpl.GfxID || n.AtkSpeed != atk || n.MoveSpeed != move || NpcActionStatus(n) != 0 {
		t.Errorf("沒有變回來 %+v", n)
	}
	n.Mimic("乙", 1, 0, nil)
	if n.AtkSpeed != atk || n.MoveSpeed != move {
		t.Error("沒有動畫資料時速度不變")
	}
}

func TestBraveNpcIsFaster(t *testing.T) {
	tmpl := &data.NpcTemplate{AtkSpeed: 1000, PassiveSpeed: 800}
	normal := NewNpc(tmpl, 1, 1, 4, 0, nil)
	tmpl.BraveSpeed = true
	brave := NewNpc(tmpl, 1, 1, 4, 0, nil)
	if normal.AtkSpeed != 1000 || brave.AtkSpeed != 750 || brave.MoveSpeed != 600 {
		t.Errorf("一般 %d，二段加速 %d／%d", normal.AtkSpeed, brave.AtkSpeed, brave.MoveSpeed)
	}
}

// 不需要 TickRegen 的怪物，呼叫了也不會有任何改變；需要的不可以漏掉。
func TestRegenerating(t *testing.T) {
	regen := NpcRegen{Amount: 3, Interval: 5}
	for _, tt := range []struct {
		name string
		npc  NpcInfo
		want bool
	}{
		{"全滿", NpcInfo{HP: 50, MaxHP: 50, MP: 9, MaxMP: 9, HPRegen: regen, MPRegen: regen}, false},
		{"沒有血也沒有魔力的商人", NpcInfo{}, false},
		{"血沒滿", NpcInfo{HP: 49, MaxHP: 50, HPRegen: regen}, true},
		{"魔力沒滿", NpcInfo{HP: 50, MaxHP: 50, MP: 1, MaxMP: 9, MPRegen: regen}, true},
		{"剛補滿，計時還沒歸零", NpcInfo{HP: 50, MaxHP: 50, HPRegen: NpcRegen{Amount: 3, Interval: 5, wait: 2}}, true},
	} {
		after := tt.npc
		after.TickRegen()
		if got, changed := tt.npc.Regenerating(), !reflect.DeepEqual(after, tt.npc); got != tt.want || changed != tt.want {
			t.Errorf("%s：需要計時=%v、有改變=%v，應該都是 %v", tt.name, got, changed, tt.want)
		}
	}
}
