package system

import (
	"math"
	"slices"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 打怪經驗與善惡的分配（Java CalcExp.calcExp）。
//
// 依仇恨比例分給所有還活著的攻擊者，寵物用自己打出的仇恨拿經驗，召喚獸的份額直接消失。
// 擊殺者有隊伍時，隊伍成員（含其寵物、召喚獸）的份額先合在一起：
// 乘上「王族隊長 5.9%」與「每位看得到的隊員 4%」的加成，
// 再依等級平方分給擊殺者與看得到的隊員；隊員自己有出手時，再依各自的仇恨分給本人與寵物。

// highLevelExpDivisors 50 級以上的經驗除數（Java charsettings.properties Lv50Exp～Lv99Exp 預設值）。
var highLevelExpDivisors = [50]float64{
	1, 1, 1, 1, 1, 1, 1, 1, 1, 1, // 50-59
	1, 1, 1, 1, 1, 2, 2, 2, 2, 2, // 60-69
	4, 4, 4, 4, 4, 8, 8, 8, 8, 16, // 70-79
	32, 64, 128, 256, 512, 1024, 2048, 4096, 8192, 16384, // 80-89
	32768, 65536, 131072, 262144, 524288, 1048576, 2097152, 4194304, 8388608, 16777216, // 90-99
}

// expPenaltyRate 等級經驗倍率（Java ExpTable.getPenaltyRate）。
func expPenaltyRate(level int16) float64 {
	if level < 50 {
		return 1
	}
	i := min(int(level)-50, len(highLevelExpDivisors)-1)
	return 1 / highLevelExpDivisors[i]
}

// expAcquirer 一個分經驗的對象：玩家、寵物或召喚獸（召喚獸只占份額、不拿經驗）。
type expAcquirer struct {
	player *world.PlayerInfo // 玩家本人
	pet    *world.PetInfo
	master *world.PlayerInfo // 寵物、召喚獸的主人
	hate   int64
}

// owner 這份仇恨屬於哪個玩家（玩家本人或寵物、召喚獸的主人）。
func (a *expAcquirer) owner() *world.PlayerInfo {
	if a.player != nil {
		return a.player
	}
	return a.master
}

// collectExpAcquirers 從仇恨列表整理出分經驗的對象。寵物、召喚獸的仇恨已算進主人，這裡把它拆出來。
func collectExpAcquirers(npc *world.NpcInfo, killer *world.PlayerInfo, ws *world.State) []*expAcquirer {
	var list []*expAcquirer
	fromCompanions := map[uint64]int64{}
	for id, hate := range npc.CompanionHate {
		var master *world.PlayerInfo
		var pet *world.PetInfo
		alive := false
		if p := ws.GetPet(id); p != nil {
			master, pet, alive = ws.GetByCharID(p.OwnerCharID), p, !p.Dead
		} else if s := ws.GetSummon(id); s != nil {
			master, alive = ws.GetByCharID(s.OwnerCharID), !s.Dead
		}
		if master == nil {
			continue
		}
		fromCompanions[master.SessionID] += int64(hate)
		if alive && hate > 0 {
			list = append(list, &expAcquirer{pet: pet, master: master, hate: int64(hate)})
		}
	}
	for sid, hate := range npc.HateList {
		p := ws.GetBySession(sid)
		own := int64(hate) - fromCompanions[sid]
		if p == nil || p.Dead || own <= 0 {
			continue
		}
		list = append(list, &expAcquirer{player: p, hate: own})
	}
	if len(list) == 0 && killer != nil && !killer.Dead {
		// 沒有記到仇恨的擊殺（例如毒、反擊）：整份給擊殺者
		list = append(list, &expAcquirer{player: killer, hate: 1})
	}
	return list
}

// distributeNpcExp 分配經驗與善惡（exp、lawful 是怪物原始值，倍率在發放時套用）。
func distributeNpcExp(npc *world.NpcInfo, killer *world.PlayerInfo, deps *handler.Deps) {
	list := collectExpAcquirers(npc, killer, deps.World)
	var totalExp, totalLawful int64
	for _, a := range list {
		totalExp += a.hate
		if a.player != nil {
			totalLawful += a.hate
		}
	}
	if totalExp == 0 {
		return
	}
	exp, lawful := int64(npc.Exp), int64(npc.Lawful)
	share := func(a *expAcquirer) (int64, int64) {
		e := exp * a.hate / totalExp
		l := int64(0)
		if a.player != nil && totalLawful > 0 {
			l = lawful * a.hate / totalLawful
		}
		return e, l
	}

	party := deps.World.Parties.GetParty(killer.CharID)
	if party == nil {
		for _, a := range list {
			e, l := share(a)
			giveAcquirerExp(a, e, l, deps)
		}
		return
	}

	inParty := func(p *world.PlayerInfo) bool { return p != nil && slices.Contains(party.Members, p.CharID) }
	var partyHate, partyLawfulHate int64
	for _, a := range list {
		if !inParty(a.owner()) {
			e, l := share(a)
			giveAcquirerExp(a, e, l, deps)
			continue
		}
		partyHate += a.hate
		if a.player != nil {
			partyLawfulHate += a.hate
		}
	}
	partyExp := float64(exp * partyHate / totalExp)
	partyLawful := float64(0)
	if totalLawful > 0 {
		partyLawful = float64(lawful * partyLawfulHate / totalLawful)
	}

	sees := func(p *world.PlayerInfo) bool {
		if killer.Known == nil {
			return false
		}
		_, ok := killer.Known.Players[p.CharID]
		return ok
	}
	var bonus, levelSum float64
	var members []*world.PlayerInfo
	for _, id := range party.Members {
		m := deps.World.GetByCharID(id)
		if m == nil {
			continue
		}
		if m == killer || sees(m) {
			levelSum += float64(m.Level) * float64(m.Level)
		}
		if m != killer && sees(m) {
			bonus += 0.04
			members = append(members, m)
		}
	}
	if leader := deps.World.GetByCharID(party.LeaderID); leader != nil && leader.ClassType == 0 && (leader == killer || sees(leader)) {
		bonus += 0.059
	}
	partyExp = math.Trunc(partyExp * (1 + bonus))
	for _, m := range append([]*world.PlayerInfo{killer}, members...) {
		dist := 0.0
		if levelSum > 0 {
			dist = float64(m.Level) * float64(m.Level) / levelSum
		}
		giveMemberExp(m, list, int64(partyExp*dist), int64(partyLawful*dist), deps)
	}
}

// giveMemberExp 隊員的份額：有出手就依自己與寵物的仇恨再分，沒出手就整份給本人。
func giveMemberExp(m *world.PlayerInfo, list []*expAcquirer, memberExp, memberLawful int64, deps *handler.Deps) {
	var own int64
	for _, a := range list {
		if a.owner() == m {
			own += a.hate
		}
	}
	if own == 0 {
		giveAcquirerExp(&expAcquirer{player: m}, memberExp, memberLawful, deps)
		return
	}
	for _, a := range list {
		if a.owner() == m {
			giveAcquirerExp(a, memberExp*a.hate/own, memberLawful, deps)
		}
	}
}

// giveAcquirerExp 發放（Java CalcExp.AddExp／AddExpPet）：玩家套用善惡倍率、50 級以上懲罰與經驗倍率；寵物套用寵物經驗倍率；召喚獸不拿。
func giveAcquirerExp(a *expAcquirer, exp, lawful int64, deps *handler.Deps) {
	switch {
	case a.player != nil:
		p := a.player
		if lawful != 0 && deps.PvP != nil {
			deps.PvP.AddLawfulFromNpc(p, int32(max(min(lawful, math.MaxInt32), math.MinInt32)))
		}
		gain := scaledExp(int32(min(exp, math.MaxInt32)), deps.Config.Rates.ExpRate*expPenaltyRate(p.Level)*expPotionRate(p))
		if gain > 0 {
			addExp(p, gain, deps)
		}
		countMonsterKill(p)
	case a.pet != nil:
		gain := scaledExp(int32(min(exp, math.MaxInt32)), deps.Config.Rates.PetExpRate)
		if gain > 0 && deps.PetLife != nil {
			deps.PetLife.AddPetExp(a.pet, gain)
			if a.master != nil {
				handler.SendPetHpMeter(a.master.Session, a.pet.ID, a.pet.HP, a.pet.MaxHP)
			}
		}
	}
}
