package system

import (
	"cmp"
	"fmt"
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
	case "equipped":
		return flag(countHeld(p.Inv, arg) > countUnequippedByID(p.Inv, arg))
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
		return flag(r.s.busy(r.npc.NpcID))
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
		applyBless(deps, p, n.Bless.SkillID, n.Bless.Seconds)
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
	if n.SetKarma != nil {
		setKarma(p, float64(*n.SetKarma))
	}
	if n.Pet != nil {
		buyPet(deps, sess, p, n.Pet.NpcID, n.Pet.Level)
	}
	if n.Follow != 0 {
		startEscort(deps, p, r.npc, n.Follow)
	}
	if n.Msg != 0 {
		handler.SendServerMessage(sess, n.Msg)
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

// 屠龍者祝福與烙印的狀態編號（Java: L1SkillId）。
const (
	skillBrandYahee  int32 = 1014 // 炎魔的烙印：能傷害火焰之影一方的首領
	skillBrandBarlog int32 = 1015 // 火焰之影的烙印：能傷害炎魔
	skillBlessCray   int32 = 4056 // 卡瑞的祝福
	skillBlessSaell  int32 = 4057 // 莎爾的祝福
)

// blessBuffs 是各祝福的能力值（Java: L1BuffUtil.effectBlessOfDragonSlayer）；烙印只有狀態。
var blessBuffs = map[int32]world.ActiveBuff{
	skillBrandYahee:  {},
	skillBrandBarlog: {},
	skillBlessCray: {DeltaMaxHP: 100, DeltaMaxMP: 50, DeltaHPR: 3, DeltaMPR: 3, DeltaEarthRes: 30,
		DeltaDmgMod: 1, DeltaHitMod: 5, DeltaWeightPct: 40},
	skillBlessSaell: {DeltaMaxHP: 80, DeltaMaxMP: 10, DeltaWaterRes: 30, DeltaAC: -8},
}

var blessGfx = map[int32]int32{skillBrandYahee: 750, skillBrandBarlog: 750, skillBlessCray: 7681, skillBlessSaell: 7680}

// applyBless 套用祝福或烙印；重複取得時重新計時，卡瑞與莎爾的祝福只能擇一。
func applyBless(deps *handler.Deps, player *world.PlayerInfo, skillID int32, seconds int) {
	buff, ok := blessBuffs[skillID]
	if !ok {
		return
	}
	switch skillID {
	case skillBlessCray:
		deps.Skill.RemoveBuffAndRevert(player, skillBlessSaell)
	case skillBlessSaell:
		deps.Skill.RemoveBuffAndRevert(player, skillBlessCray)
	}
	deps.Skill.RemoveBuffAndRevert(player, skillID)
	buff.SkillID, buff.TicksLeft = skillID, seconds*5
	deps.Skill.ApplyBuffStats(player, &buff)
	player.AddBuff(&buff)

	sess := player.Session
	switch skillID {
	case skillBrandYahee:
		handler.SendIconBrand(sess, 1, uint16(seconds))
	case skillBrandBarlog:
		handler.SendIconBrand(sess, 2, uint16(seconds))
	}
	handler.BroadcastEffectOnPlayer(sess, player, blessGfx[skillID], deps)
	handler.SendPlayerStatus(sess, player)
	handler.SendAbilityScores(sess, player)
	handler.UpdatePartyMiniHP(player, deps)
}
