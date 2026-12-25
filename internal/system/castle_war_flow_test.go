package system

// 宣戰、攻城戰排程、王冠佔領、投石車的流程測試。

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

type siege struct {
	*fullWorld
	castle           *CastleSystem
	war              *WarSystem
	info             *handler.CastleInfo
	red, blue        *world.ClanInfo
	attacker, keeper *world.PlayerInfo
}

// newSiege 建立兩個血盟：守方持有肯特城，攻方盟主站在城外。
func newSiege(t *testing.T) *siege {
	t.Helper()
	w := newFullWorld(t)
	s := &siege{fullWorld: w, castle: w.deps.Castle.(*CastleSystem), war: w.deps.War.(*WarSystem)}
	s.attacker = w.player(t, 1, "攻方")
	s.keeper = w.player(t, 2, "守方")
	for i, p := range []*world.PlayerInfo{s.attacker, s.keeper} {
		p.ClassType, p.Level, p.MapID = 0, 60, 4
		p.ClanID, p.ClanRank = int32(100+i), world.ClanRankPrince
		clan := &world.ClanInfo{
			ClanID: p.ClanID, ClanName: p.Name + "盟", LeaderID: p.CharID, LeaderName: p.Name,
			EmblemID: 1, Members: map[int32]*world.ClanMember{},
		}
		w.deps.World.Clans.AddClan(clan)
		w.deps.World.Clans.AddMember(clan.ClanID, &world.ClanMember{CharID: p.CharID, CharName: p.Name})
	}
	s.red, s.blue = w.deps.World.Clans.GetClan(100), w.deps.World.Clans.GetClan(101)
	s.blue.HasCastle = 1
	// 正式的禮物表是空的，這裡改用測試用禮物表驗證發放
	gifts := filepath.Join(t.TempDir(), "gifts.yaml")
	if err := os.WriteFile(gifts, []byte("gifts:\n  - castle_id: 1\n    items:\n      - { item_id: 40308, count: 7 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	table, err := data.LoadWarGiftTable(gifts)
	if err != nil {
		t.Fatal(err)
	}
	w.deps.WarGifts = table
	s.info = &handler.CastleInfo{CastleID: 1, Name: "肯特", OwnerClanID: s.blue.ClanID, WarTime: time.Now().Add(time.Hour)}
	s.castle.castles[1] = s.info
	s.castle.warEnd[1] = s.info.WarTime.Add(2 * time.Hour)
	return s
}

// declare 讓攻方盟主先走到城外再宣戰，然後回到原地；城堡範圍內有盟員就不能宣戰。
func (s *siege) declare() {
	x, y, mapID := s.attacker.X, s.attacker.Y, s.attacker.MapID
	s.attacker.X, s.attacker.Y, s.attacker.MapID = 32600, 32800, 0
	s.war.DeclareWar(s.attacker.Session, s.attacker, s.blue.ClanName)
	s.attacker.X, s.attacker.Y, s.attacker.MapID = x, y, mapID
}

func (s *siege) sess(p *world.PlayerInfo) *l1net.Session { return p.Session }

func (s *siege) countNpc(npcID int32) (n int) {
	for _, x := range s.deps.World.NpcList() {
		if x.NpcID == npcID {
			n++
		}
	}
	return n
}

func TestDeclareWarRequirements(t *testing.T) {
	s := newSiege(t)
	declare := func() int {
		s.war.DeclareWar(s.attacker.Session, s.attacker, s.blue.ClanName)
		return len(s.war.GetActiveWars())
	}

	s.attacker.ClassType = 1
	if declare() != 0 {
		t.Fatal("非君主不可宣戰")
	}
	s.attacker.ClassType, s.attacker.ClanID = 0, 0
	if declare() != 0 {
		t.Fatal("沒有血盟不可宣戰")
	}
	s.attacker.ClanID, s.red.LeaderID = s.red.ClanID, 999
	if declare() != 0 {
		t.Fatal("非盟主不可宣戰")
	}
	s.red.LeaderID, s.red.EmblemID = s.attacker.CharID, 0
	if declare() != 0 {
		t.Fatal("沒有盟徽不可宣戰")
	}
	s.red.EmblemID = 1 // 有盟徽就好，關閉顯示也能宣戰
	s.war.DeclareWar(s.attacker.Session, s.attacker, "不存在")
	s.war.DeclareWar(s.attacker.Session, s.attacker, s.red.ClanName)
	if declare() != 0 {
		t.Fatal("攻城戰期間外不可對城主宣戰")
	}
	s.info.IsWar = true
	s.attacker.Level = 24
	if declare() != 0 {
		t.Fatal("等級不足不可宣戰")
	}
	s.attacker.Level, s.red.HasCastle = 60, 2
	if declare() != 0 {
		t.Fatal("已有城堡不可宣戰")
	}
	s.red.HasCastle = 0
	if declare() != 1 || declare() != 1 {
		t.Fatalf("應只建立一場攻城戰，實際 %d", len(s.war.GetActiveWars()))
	}
	if !s.war.IsWar(s.red.ClanName, s.blue.ClanName) || !s.war.IsClanInWar(s.red.ClanName) {
		t.Fatal("宣戰後應為交戰狀態")
	}

	// 攻城戰不可休戰，只能投降
	s.war.CeaseWar(s.attacker.Session, s.attacker, s.blue.ClanName)
	if !s.war.IsClanInWar(s.red.ClanName) {
		t.Fatal("攻城戰不可休戰")
	}
	s.war.SurrenderWar(s.attacker.Session, s.attacker, s.blue.ClanName)
	if len(s.war.GetActiveWars()) != 0 {
		t.Fatal("唯一的攻方投降後戰爭應結束")
	}
}

func TestSimulationWarCeaseAndCastleCease(t *testing.T) {
	s := newSiege(t)
	s.blue.HasCastle, s.info.OwnerClanID = 0, 0
	s.war.DeclareWar(s.attacker.Session, s.attacker, s.blue.ClanName)
	s.war.AnswerSimWar(s.keeper, msgSimWarDeclare, s.attacker.CharID, true)
	s.war.DeclareWar(s.attacker.Session, s.attacker, s.blue.ClanName)
	if len(s.war.GetActiveWars()) != 1 {
		t.Fatalf("血盟戰應只有一場，實際 %d", len(s.war.GetActiveWars()))
	}
	s.war.CeaseWar(s.keeper.Session, s.keeper, s.red.ClanName)
	s.war.AnswerSimWar(s.attacker, msgSimWarCease, s.keeper.CharID, true)
	if s.war.IsWar(s.red.ClanName, s.blue.ClanName) {
		t.Fatal("休戰後不應再交戰")
	}

	s.blue.HasCastle, s.info.OwnerClanID, s.info.IsWar = 1, s.blue.ClanID, true
	s.war.DeclareWar(s.attacker.Session, s.attacker, s.blue.ClanName)
	s.war.CeaseCastleWar(1)
	if len(s.war.GetActiveWars()) != 0 {
		t.Fatal("時間到後攻城戰應結束")
	}
	s.info.IsWar = true
	s.war.CheckCastleWar(s.attacker.Session)
}

func TestSiegeScheduleCrownAndTransfer(t *testing.T) {
	s := newSiege(t)
	cfg := s.deps.Castles.Get(1)
	ticker := NewCastleWarTickSystem(s.castle)
	s.attacker.X, s.attacker.Y = cfg.Tower.X, cfg.Tower.Y
	bystander := s.player(t, 3, "路人")
	bystander.X, bystander.Y = cfg.Tower.X+1, cfg.Tower.Y

	ticker.Update(time.Second)
	if s.info.IsWar {
		t.Fatal("時間未到不應開戰")
	}
	s.info.WarTime = time.Now().Add(-time.Minute)
	s.castle.warEnd[1] = s.info.WarTime.Add(2 * time.Hour)
	s.info.PublicMoney, s.info.TaxRate = 5000, 40
	ticker.Update(time.Second)
	if !s.info.IsWar || s.info.PublicMoney != 0 || s.info.TaxRate != 10 {
		t.Fatalf("開戰狀態錯誤 %+v", *s.info)
	}
	if !s.castle.IsAnyWarNow() || s.countNpc(81122) == 0 {
		t.Fatal("開戰應有戰爭旗")
	}
	if s.castle.CheckInWarArea(1, bystander.X, bystander.Y, 4) {
		t.Fatal("非城盟玩家應被傳出城")
	}

	// 王冠出現在塔的位置
	tower := &world.NpcInfo{ID: world.NextNpcID(), NpcID: 81111, X: cfg.Tower.X, Y: cfg.Tower.Y, MapID: 4}
	s.castle.OnTowerDeath(&world.NpcInfo{NpcID: 81190, X: cfg.Tower.X, Y: cfg.Tower.Y, MapID: 4})
	if s.countNpc(81125) != 0 {
		t.Fatal("亞丁子塔不生王冠")
	}
	s.castle.OnTowerDeath(tower)
	var crown *world.NpcInfo
	for _, x := range s.deps.World.NpcList() {
		if x.NpcID == 81125 {
			crown = x
		}
	}
	if crown == nil {
		t.Fatal("守護塔倒下應生成王冠")
	}
	s.attacker.X, s.attacker.Y = crown.X, crown.Y

	click := func() int32 {
		s.castle.HandleCrownClick(s.attacker.Session, s.attacker, crown)
		return s.info.OwnerClanID
	}
	s.attacker.Dead = true
	click()
	s.attacker.Dead, s.attacker.ClassType = false, 1
	click()
	s.attacker.ClassType, s.red.LeaderID = 0, 999
	click()
	s.red.LeaderID, s.red.HasCastle = s.attacker.CharID, 2
	click()
	s.red.HasCastle = 0
	s.attacker.X += 5
	click()
	s.attacker.X = crown.X
	if click() != s.blue.ClanID {
		t.Fatal("未宣戰或條件不符時不可佔領")
	}
	s.declare()
	if click() != s.red.ClanID {
		t.Fatal("宣戰後點擊王冠應佔領城堡")
	}
	if s.red.HasCastle != 1 || s.blue.HasCastle != 0 || s.countNpc(81125) != 0 {
		t.Fatalf("佔領後狀態錯誤 red=%d blue=%d", s.red.HasCastle, s.blue.HasCastle)
	}
	if s.castle.GetCastleByOwnerClan(s.red.ClanID) != s.info {
		t.Fatal("應查得到新城主")
	}

	// 時間到：禮物給新城主，下次攻城戰排到一個間隔（預設 4 天）後
	next := s.info.WarTime.Add(s.castle.warInterval())
	s.castle.warEnd[1] = time.Now().Add(-time.Second)
	before := len(s.attacker.Inv.Items)
	ticker.Update(time.Second)
	if s.info.IsWar || !s.info.WarTime.Equal(next) || s.countNpc(81122) != 0 {
		t.Fatalf("結束狀態錯誤 %+v", *s.info)
	}
	if got := total(s.attacker, world.AdenaItemID); got != 7 || len(s.attacker.Inv.Items) <= before {
		t.Fatalf("城主成員應收到攻城戰禮物，金幣=%d", got)
	}
}

func TestCatapults(t *testing.T) {
	s := newSiege(t)
	s.castle.SpawnCatapults(1)
	var attack, defence *world.NpcInfo
	for _, x := range s.deps.World.NpcList() {
		switch x.NpcID {
		case 90327:
			attack = x
		case 90329:
			defence = x
		}
	}
	if attack == nil || defence == nil {
		t.Fatal("應生成投石車")
	}

	if s.castle.CanDamageCatapult(s.attacker, defence) {
		t.Fatal("非攻城戰期間不可攻擊投石車")
	}
	s.info.IsWar = true
	if s.castle.CanDamageCatapult(s.attacker, defence) {
		t.Fatal("未宣戰不可攻擊投石車")
	}
	s.war.DeclareWar(s.attacker.Session, s.attacker, s.blue.ClanName)
	if !s.castle.CanDamageCatapult(s.attacker, defence) || s.castle.CanDamageCatapult(s.attacker, attack) {
		t.Fatal("攻方只能打守方投石車")
	}
	if !s.castle.CanDamageCatapult(s.keeper, attack) || s.castle.CanDamageCatapult(s.keeper, defence) {
		t.Fatal("守方只能打攻方投石車")
	}

	// 沒有炸彈不能發射
	s.attacker.X, s.attacker.Y = 33108, 32770
	s.attacker.HP, s.attacker.MaxHP = 1000, 1000
	s.castle.HandleCatapultAction(s.attacker.Session, s.attacker, attack, "0-1")
	if attack.ShellDamageTime != 0 {
		t.Fatal("沒有炸彈不應發射")
	}
	give(t, s.deps, s.attacker, 82500, 2)
	s.castle.HandleCatapultAction(s.attacker.Session, s.attacker, attack, "0-1")
	s.castle.HandleCatapultAction(s.attacker.Session, s.attacker, attack, "0-1") // 冷卻中
	if total(s.attacker, 82500) != 1 {
		t.Fatalf("冷卻中不應再耗彈，剩 %d", total(s.attacker, 82500))
	}
	attack.ShellDamageTime, attack.ShellSilenceTime = 0, 0
	s.castle.HandleCatapultAction(s.attacker.Session, s.attacker, attack, "1-11")
	if total(s.attacker, 82500) != 0 {
		t.Fatal("炸彈應用完")
	}
	s.castle.applyCatapultDamage(s.attacker, attack)
	if s.attacker.HP != 1000-300 && s.attacker.HP != 1000-600 {
		t.Fatalf("砲彈傷害錯誤 HP=%d", s.attacker.HP)
	}
	s.attacker.HP = 100
	s.castle.applyCatapultDamage(s.attacker, attack)
	if !s.attacker.Dead {
		t.Fatal("血量不足應死亡")
	}
	s.castle.applyCatapultSilence(s.keeper)
	if !s.keeper.Silenced {
		t.Fatal("沉默砲彈應造成沉默")
	}
	s.castle.ClearCatapults(1)
	if s.countNpc(90327) != 0 {
		t.Fatal("投石車應清除")
	}
}

// 守護塔只有在攻城戰中、已宣戰的攻方可以打；亞丁主塔要等四座子塔倒下。
func TestTowerDamageRules(t *testing.T) {
	s := newSiege(t)
	tower := s.npc(t, 81111, 33168, 32779)
	outside := s.npc(t, 81111, 33000, 32000)
	if s.castle.CanDamageTower(s.attacker, outside) {
		t.Fatal("城外的塔不屬於任何城堡")
	}
	if s.castle.CanDamageTower(s.attacker, tower) {
		t.Fatal("非攻城戰期間不可攻擊")
	}
	s.info.IsWar = true
	if s.castle.CanDamageTower(s.attacker, tower) {
		t.Fatal("未宣戰不可攻擊")
	}
	s.war.DeclareWar(s.attacker.Session, s.attacker, s.blue.ClanName)
	if !s.castle.CanDamageTower(s.attacker, tower) {
		t.Fatal("已宣戰的攻方應可攻擊")
	}
	if s.castle.CanDamageTower(s.keeper, tower) {
		t.Fatal("城主血盟不可攻擊自家塔")
	}
	s.attacker.ClanID = 0
	if s.castle.CanDamageTower(s.attacker, tower) {
		t.Fatal("沒有血盟不可攻擊")
	}
	s.attacker.ClanID = s.red.ClanID

	// 亞丁城：4 座子塔至少倒 3 座（只剩 1 座以下存活）才可攻擊主塔（Java L1TowerInstance）
	aden := s.deps.Castles.Get(7)
	if aden == nil {
		t.Skip("沒有亞丁城設定")
	}
	s.castle.castles[7] = &handler.CastleInfo{CastleID: 7, Name: aden.Name, OwnerClanID: s.blue.ClanID, IsWar: true}
	main := s.npc(t, 81189, aden.Tower.X, aden.Tower.Y)
	main.MapID = aden.Tower.Map
	var subs []*world.NpcInfo
	for i, id := range []int32{81190, 81191, 81192, 81193} {
		sub := s.npc(t, id, aden.Tower.X+2+int32(i), aden.Tower.Y)
		sub.MapID = aden.Tower.Map
		subs = append(subs, sub)
	}
	subs[0].Dead, subs[1].Dead = true, true
	if s.castle.CanDamageTower(s.attacker, main) {
		t.Fatal("只倒 2 座子塔時不可攻擊亞丁主塔")
	}
	subs[2].Dead = true
	if !s.castle.CanDamageTower(s.attacker, main) {
		t.Fatal("倒下 3 座子塔後應可攻擊主塔")
	}
}
