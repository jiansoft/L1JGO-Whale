package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

func TestGMCommandSystemEffects(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	gm := w.deps.GMCmd.(*GMCommandSystem)
	sess := p.Session

	gm.SetLevel(sess, p, 52)
	if p.Level != 52 || p.MaxHP <= 0 || p.HP != p.MaxHP || p.MP != p.MaxMP || p.Exp != int32(w.deps.Scripting.ExpForLevel(52)) {
		t.Errorf("等級=%d HP=%d/%d MP=%d/%d 經驗=%d", p.Level, p.HP, p.MaxHP, p.MP, p.MaxMP, p.Exp)
	}

	p.Dead = true
	gm.SetHP(sess, p, int(p.MaxHP)+100)
	if p.Dead || p.HP != p.MaxHP {
		t.Errorf("設定 HP 應復活並提高上限：死亡=%v HP=%d/%d", p.Dead, p.HP, p.MaxHP)
	}
	gm.SetMP(sess, p, int(p.MaxMP)+50)
	if p.MP != p.MaxMP {
		t.Errorf("MP=%d/%d", p.MP, p.MaxMP)
	}
	p.Dead, p.HP, p.MP = true, 1, 1
	gm.FullHeal(sess, p)
	if p.Dead || p.HP != p.MaxHP || p.MP != p.MaxMP {
		t.Error("補滿應復活")
	}

	for i, stat := range []string{"STR", "dex", "con", "wis", "int", "cha", "luck"} {
		gm.SetStat(sess, p, stat, int16(20+i))
	}
	if p.Str != 20 || p.Dex != 21 || p.Con != 22 || p.Wis != 23 || p.Intel != 24 || p.Cha != 25 {
		t.Errorf("能力值 %d %d %d %d %d %d", p.Str, p.Dex, p.Con, p.Wis, p.Intel, p.Cha)
	}

	if _, ok := gm.BreakWeapon(p, 5); ok {
		t.Error("沒拿武器不應成功")
	}
	if _, ok := gm.BreakWeapon(nil, 5); ok {
		t.Error("沒有角色不應成功")
	}
	sword := give(t, w.deps, p, 35, 1)
	p.Equip.Set(world.SlotWeapon, sword)
	sword.Equipped = true
	for _, c := range []struct{ in, want int8 }{{0, 1}, {-5, 1}, {9, 9}, {127, 127}} {
		if name, ok := gm.BreakWeapon(p, c.in); !ok || name == "" || sword.Durability != c.want {
			t.Errorf("損壞 %d：耐久=%d", c.in, sword.Durability)
		}
	}

	before := p.Inv.FindByItemID(world.AdenaItemID)
	gm.GiveGold(sess, p, 1234)
	if got := p.Inv.FindByItemID(world.AdenaItemID); got == nil || (before == nil && got.Count != 1234) {
		t.Errorf("金幣=%v", got)
	}
	// 沒有道具建立系統時走備援路徑
	w.deps.ItemCreate = nil
	gm.GiveGold(sess, p, 1)
	gm.GiveItem(sess, p, 40010, 3, 0)
	gm.GiveItem(sess, p, 35, 2, 7)
	gm.GiveItem(sess, p, 999999999, 1, 0)
	if p.Inv.FindByItemID(world.AdenaItemID).Count != 1235 || p.Inv.FindByItemID(40010) == nil {
		t.Error("備援路徑沒有給到道具")
	}
	swords := 0
	for _, it := range p.Inv.Items {
		if it.ItemID == 35 && it.EnchantLvl == 7 {
			swords++
		}
	}
	if swords != 2 {
		t.Errorf("+7 劍應有兩把獨立的，實際 %d", swords)
	}

	for _, c := range []struct{ delta, want int32 }{{100000, 32767}, {-100000, -32768}, {500, -32268}} {
		gm.AdjustLawful(sess, p, c.delta)
		if p.Lawful != c.want {
			t.Errorf("正義值 %+d 後=%d", c.delta, p.Lawful)
		}
	}
	gm.AdjustLawful(sess, nil, 1)
	for _, ptype := range []byte{1, 2, 3, 4, 99} {
		gm.ApplyPoison(p, ptype)
	}
	w.drain()
}
