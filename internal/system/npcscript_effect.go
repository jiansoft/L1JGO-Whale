package system

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// ScriptValue 提供條件運算式的變數（見 data.ScriptVars）。
func (r *scriptRun) ScriptValue(name string, arg int32) int64 {
	p := r.player
	switch name {
	case "level":
		return int64(p.Level)
	case "royal":
		return flag(p.ClassType == 0)
	case "knight":
		return flag(p.ClassType == 1)
	case "elf":
		return flag(p.ClassType == 2)
	case "wizard":
		return flag(p.ClassType == 3)
	case "darkelf":
		return flag(p.ClassType == 4)
	case "dragonknight":
		return flag(p.ClassType == 5)
	case "illusionist":
		return flag(p.ClassType == 6)
	case "quest":
		return int64(p.QuestStep(arg))
	case "item":
		return int64(countHeld(p.Inv, arg))
	case "charge": // 道具剩下幾次
		if it := p.Inv.FindByItemID(arg); it != nil {
			return int64(it.ChargeCount)
		}
		return 0
	case "equipped":
		return flag(countHeld(p.Inv, arg) > countUnequippedByID(p.Inv, arg))
	case "hometown":
		return int64(p.HomeTownID)
	case "karma":
		return int64(p.Karma)
	case "karma_level":
		return int64(karmaLevel(p.Karma))
	case "poly":
		if p.TempCharGfx != 0 {
			return int64(p.TempCharGfx)
		}
		return int64(p.ClassID)
	case "lawful":
		return int64(p.Lawful)
	case "sex":
		return int64(p.Sex)
	case "polymorphed":
		return flag(p.TempCharGfx != 0 && p.TempCharGfx != p.ClassID)
	case "rand":
		return int64(world.RandInt(int(arg)))
	case "busy":
		return flag(r.s.busy(r.npcID()))
	case "map":
		return int64(p.MapID)
	case "x":
		return int64(p.X)
	case "y":
		return int64(p.Y)
	case "status":
		return flag(p.HasBuff(arg))
	case "alive":
		return flag(npcAlive(r.s.deps.World.NpcList(), arg))
	case "near":
		return flag(npcAlive(r.s.deps.World.GetNearbyNpcsInShow(p.X, p.Y, p.MapID, p.ShowID), arg))
	case "night":
		hour := world.GameTimeNow().Hour()
		return flag(hour < 6 || hour >= 20)
	case "players_on_map":
		count := int64(0)
		r.s.deps.World.AllPlayers(func(other *world.PlayerInfo) {
			if int32(other.MapID) == arg {
				count++
			}
		})
		return count
	}
	return r.clanValue(name, arg)
}

func (r *scriptRun) clanValue(name string, arg int32) int64 {
	clan := r.s.deps.World.Clans.GetClan(r.player.ClanID)
	if clan == nil {
		return 0
	}
	switch name {
	case "clan_leader":
		return flag(clan.LeaderID == r.player.CharID)
	case "castle":
		return flag(clan.HasCastle == arg)
	}
	return 0
}

func npcAlive(npcs []*world.NpcInfo, npcID int32) bool {
	return slices.ContainsFunc(npcs, func(n *world.NpcInfo) bool { return n.NpcID == npcID && !n.Dead })
}

func flag(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// apply 執行對話與道具以外的效果。
func (r *scriptRun) apply(n *data.NpcScript) {
	deps, sess, p := r.s.deps, r.sess, r.player
	for _, id := range n.Discard {
		consumeUnequipped(sess, p, id, countUnequippedByID(p.Inv, id))
	}
	r.sell(n.Sell)
	if n.Charge != nil {
		r.charge(n.Charge)
	}
	if n.Heal {
		p.HP, p.MP, p.Dirty = p.MaxHP, p.MaxMP, true
		handler.SendHpUpdate(sess, p)
		handler.SendMpUpdate(sess, p)
		handler.BroadcastEffectOnPlayer(sess, p, 830, deps)
		handler.SendServerMessage(sess, 77) // 你覺得舒服多了
		handler.UpdatePartyMiniHP(p, deps)
	}
	if n.Haste > 0 {
		deps.ItemUse.ApplyHaste(sess, p, n.Haste, 755)
		handler.SendServerMessage(sess, 183) // 身體因魔力而輕飄飄的
	}
	for _, id := range n.Buffs {
		deps.Skill.ApplyGMBuff(p, id)
	}
	if n.Bless != nil {
		id := n.Bless.SkillID
		if id == 0 && r.item != nil {
			id = r.item.ItemID
		}
		applyBless(deps, p, id, n.Bless.Seconds)
	}
	if n.Poly != nil {
		r.polymorph(n.Poly)
	}
	if n.Exp > 0 {
		addExp(p, n.Exp, deps)
	}
	if n.NextExp {
		level := int(p.Level)
		addExp(p, int32(deps.Scripting.ExpForLevel(level+1)-deps.Scripting.ExpForLevel(level)), deps)
	}
	if n.Karma != 0 {
		addKarma(deps, p, n.Karma)
	}
	if n.Contribution != 0 {
		p.Contribution += n.Contribution
		p.Dirty = true
	}
	if n.SetKarma != nil {
		setKarma(p, float64(*n.SetKarma))
	}
	if n.Pet != nil {
		buyPet(deps, sess, p, n.Pet.NpcID, n.Pet.Level)
	}
	if n.Follow != 0 {
		startEscort(deps, p, r.npc, n.Follow)
	}
	if n.Summon != nil {
		summonNear(deps, p, n.Summon)
	}
	if n.Effect != nil {
		handler.BroadcastEffectOnPlayer(sess, p, n.Effect.ID+int32(world.RandInt(max(n.Effect.Range, 1))), deps)
	}
	if n.Sound != 0 {
		handler.BroadcastSound(p, n.Sound, deps)
	}
	switch {
	case n.Msg == 0:
	case r.item != nil:
		handler.SendServerMessageArgs(sess, n.Msg, r.item.Name)
	default:
		handler.SendServerMessage(sess, n.Msg)
	}
	if n.UseUp && r.item != nil && !r.aborted {
		r.useUp(r.item)
	}
}

// sell 把身上未裝備的道具全部換成金幣。
func (r *scriptRun) sell(prices []data.NpcScriptItem) {
	for _, p := range prices {
		n := min(countUnequippedByID(r.player.Inv, p.ItemID), world.MaxStackCount/p.Amount)
		if n > 0 {
			r.exchange(&data.NpcScriptMake{
				Items:     []data.NpcScriptItem{{ItemID: world.AdenaItemID, Amount: n * p.Amount}},
				Materials: []data.NpcScriptItem{{ItemID: p.ItemID, Amount: n}},
			}, 1)
		}
	}
}

func (r *scriptRun) charge(c *data.NpcScriptItem) {
	it := r.player.Inv.FindByItemID(c.ItemID)
	if it == nil {
		return
	}
	it.ChargeCount = int16(c.Amount)
	r.player.Dirty = true
	handler.SendItemStatusUpdate(r.sess, it, r.s.deps.Items.Get(c.ItemID))
}

func (r *scriptRun) polymorph(poly *data.NpcScriptPoly) {
	deps := r.s.deps
	if isDragonKnightAwakened(r.player) {
		handler.SendServerMessage(r.sess, 1384) // 目前狀態中無法變身
		r.aborted = true
		return
	}
	if poly.PolyID == 0 {
		deps.Polymorph.UndoPoly(r.player)
		return
	}
	id := poly.PolyID
	if poly.Range > 1 {
		id += int32(world.RandInt(poly.Range))
	}
	deps.Polymorph.DoPoly(r.player, id, poly.Seconds, cmp.Or(poly.Cause, data.PolyCauseNPC))
}

// page 把對話頁編號的 {a-b} 換成隨機數字，並代入 $name、$karma。
func (r *scriptRun) page(html *data.NpcScriptHtml) (string, []string) {
	id := html.ID
	if prefix, span, ok := strings.Cut(strings.TrimSuffix(id, "}"), "{"); ok {
		var low, high int
		if _, err := fmt.Sscanf(span, "%d-%d", &low, &high); err == nil && high >= low {
			id = prefix + strconv.Itoa(low+world.RandInt(high-low+1))
		}
	}
	args := make([]string, len(html.Args))
	for i, a := range html.Args {
		switch a {
		case "$name":
			a = r.player.Name
		case "$karma":
			a = strconv.Itoa(int(karmaPercent(r.player.Karma)))
		}
		args[i] = a
	}
	return id, args
}
