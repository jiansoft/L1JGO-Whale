package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
)

func TestBuffsAndQuests(t *testing.T) {
	p := &PlayerInfo{}
	if p.HasBuff(1) || p.GetBuff(1) != nil || p.RemoveBuff(1) != nil || p.QuestStep(3) != 0 {
		t.Fatal("空角色不應有 buff 或任務")
	}
	first, second := &ActiveBuff{SkillID: 1}, &ActiveBuff{SkillID: 1}
	if p.AddBuff(first) != nil || p.AddBuff(second) != first || !p.HasBuff(1) || p.GetBuff(1) != second {
		t.Fatal("同技能應取代舊 buff")
	}
	if p.RemoveBuff(1) != second || p.HasBuff(1) {
		t.Fatal("移除 buff 錯誤")
	}
	p.SetQuestStep(3, 255)
	if !p.IsQuestDone(3) || p.QuestStep(3) != 255 {
		t.Fatal("任務狀態錯誤")
	}
	p.SetQuestStep(3, 0)
	if _, kept := p.Quests[3]; kept {
		t.Fatal("歸零應刪除紀錄")
	}
}

func TestInventory(t *testing.T) {
	inv := NewInventory()
	adena := inv.AddItem(AdenaItemID, 100, "金幣", 1, 0, true, 1)
	if again := inv.AddItem(AdenaItemID, 50, "金幣", 1, 0, true, 1); again != adena || inv.GetAdena() != 150 || inv.Size() != 1 {
		t.Fatal("可堆疊道具應合併")
	}
	sword := inv.AddItemWithID(900, 1, 1, "劍", 2, 30000, false, 1)
	if sword.ObjectID != 900 || inv.FindByObjectID(900) != sword || inv.FindByItemID(1) != sword || inv.FindByObjectID(1) != nil {
		t.Fatal("道具查詢錯誤")
	}
	light := inv.AddItem(2, 1, "羽毛", 3, 1, false, 1)
	if inv.TotalWeight() != 31 { // 30 + 不足 1 進位為 1
		t.Fatalf("重量=%d", inv.TotalWeight())
	}
	if inv.RemoveItem(adena.ObjectID, 50) || adena.Count != 100 || !inv.RemoveItem(adena.ObjectID, 100) || inv.RemoveItem(12345, 1) {
		t.Fatal("移除道具錯誤")
	}
	if inv.GetAdena() != 0 || !inv.RemoveItem(light.ObjectID, 1) || inv.IsFull() {
		t.Fatal("移除後狀態錯誤")
	}
	for range MaxInventorySize {
		inv.AddItem(3, 1, "x", 0, 0, false, 1)
	}
	if !inv.IsFull() {
		t.Fatal("應為滿背包")
	}
}

func TestWeight(t *testing.T) {
	if MaxWeight(10, 10) != 1650 {
		t.Fatalf("負重上限=%d", MaxWeight(10, 10))
	}
	p := &PlayerInfo{Str: 10, Con: 10}
	p.AddBuff(&ActiveBuff{SkillID: 14})
	p.WeightBonus, p.WeightBonusPct = 20, 10
	if got := PlayerMaxWeight(p); got != (1650+180+20)*110/100 {
		t.Fatalf("加成後=%d", got)
	}

	inv := NewInventory()
	if inv.Weight242(100) != 0 || inv.Weight242(0) != 0 {
		t.Fatal("空背包應為 0")
	}
	inv.AddItem(1, 1, "", 0, 50000, false, 1)
	if inv.Weight242(100) != 121 || inv.Weight242(50) != 242 || inv.Weight242(10) != 242 {
		t.Fatalf("重量條=%d", inv.Weight242(100))
	}
	if inv.IsOverWeight(0, 51) || !inv.IsOverWeight(1, 51) || inv.IsOverWeight(48000, 100) || !inv.IsOverWeight(50000, 100) {
		t.Fatal("超重判斷錯誤")
	}
}

func TestItemHelpers(t *testing.T) {
	for id, want := range map[int32]uint16{40318: 166, 40319: 569, 40321: 837, 49158: 3674, 49157: 3605, 49156: 3606, 1: 0} {
		if ItemDescID(id) != want {
			t.Errorf("ItemDescID(%d)=%d", id, ItemDescID(id))
		}
	}
	for _, tt := range []struct {
		identified bool
		bless      byte
		want       byte
	}{{true, 0, 0}, {true, 2, 2}, {false, 0, 3}, {false, 129, 129}} {
		if got := EffectiveBless(&InvItem{Identified: tt.identified, Bless: tt.bless}); got != tt.want {
			t.Errorf("%+v → %d", tt, got)
		}
	}
	if RandInt(0) != 0 || RandInt(-1) != 0 || RandInt(1) != 0 {
		t.Error("RandInt 邊界錯誤")
	}
	a, b := NextItemObjID(), NextItemObjID()
	if b != a+1 || NextNpcID() == NextNpcID() || NextGroundItemID() == NextGroundItemID() || NextDoorID() == NextDoorID() || NextGroundEffectID() == NextGroundEffectID() {
		t.Error("ID 應遞增")
	}
	SetItemObjIDStart(1000)
	SetEmblemIDStart(50)
	if NextItemObjID() != 1001 || NextEmblemID() != 51 {
		t.Error("起始值未生效")
	}
}

func TestEquipment(t *testing.T) {
	var e Equipment
	item := &InvItem{}
	e.Set(SlotWeapon, item)
	e.Set(SlotNone, item)
	e.Set(SlotMax, item)
	if e.Get(SlotWeapon) != item || e.Weapon() != item || e.Get(SlotNone) != nil || e.Get(SlotMax) != nil {
		t.Fatal("裝備欄讀寫錯誤")
	}

	// 每個防具類型對到各自的欄位，且客戶端索引存在
	types := []string{"helm", "armor", "T", "cloak", "glove", "boots", "shield", "guarder", "ring", "amulet", "earring",
		"belt", "runeword_left", "rune2", "earring2", "pants", "expand1", "expand2", "expand3", "expand4", "badge", "pauldron"}
	seen := map[EquipSlot]bool{}
	for _, typ := range types {
		slot := ArmorSlotFromType(typ)
		if slot == SlotNone || seen[slot] || EquipClientIndex(slot) == 0 {
			t.Errorf("%s → 欄位 %d", typ, slot)
		}
		seen[slot] = true
	}
	if ArmorSlotFromType("necklace") != SlotAmulet || ArmorSlotFromType("t_shirts") != SlotTShirt || ArmorSlotFromType("?") != SlotNone {
		t.Error("別名或未知類型錯誤")
	}
	for _, slot := range []EquipSlot{SlotWeapon, SlotRing3, SlotRing4} {
		if EquipClientIndex(slot) == 0 {
			t.Errorf("欄位 %d 沒有索引", slot)
		}
	}
	if EquipClientIndex(SlotNone) != 0 || !IsAccessorySlot(SlotRing4) || IsAccessorySlot(SlotHelm) {
		t.Error("飾品判斷錯誤")
	}
	// Java ItemTable._weaponId
	for weapon, want := range map[string]byte{"sword": 4, "dagger": 46, "tohandsword": 50, "bow": 20, "singlebow": 20,
		"spear": 24, "singlespear": 24, "chainsword": 24, "blunt": 11, "tohandblunt": 11, "staff": 40, "tohandstaff": 40,
		"claw": 58, "kiringku": 58, "tohandkiringku": 58, "edoryu": 54, "gauntlet": 62, "": 0} {
		if WeaponVisualID(weapon) != want {
			t.Errorf("%q 外觀=%d", weapon, WeaponVisualID(weapon))
		}
	}
	// Java L1Weapon.isTwohandedWeapon
	for _, weapon := range []string{"tohandsword", "tohandblunt", "tohandstaff", "tohandkiringku", "bow", "spear", "claw", "edoryu", "chainsword"} {
		if !IsTwoHanded(weapon) {
			t.Errorf("%s 是雙手武器", weapon)
		}
	}
	for _, weapon := range []string{"sword", "dagger", "blunt", "staff", "singlebow", "singlespear", "gauntlet", "kiringku", ""} {
		if IsTwoHanded(weapon) {
			t.Errorf("%q 不是雙手武器", weapon)
		}
	}
}

func TestDoor(t *testing.T) {
	d := &DoorInfo{X: 10, Y: 20, MaxHP: 600, HP: 600, OpenStatus: DoorActionClose}
	if d.IsPassable() || d.PackStatus() != DoorActionClose || !d.Open() || d.Open() || d.PackStatus() != DoorActionOpen || !d.Close() || d.Close() {
		t.Fatal("開關門錯誤")
	}
	// 每扣 1/6 換一個受損外觀
	for _, want := range []byte{DoorActionDmg1, DoorActionDmg2, DoorActionDmg3, DoorActionDmg4, DoorActionDmg5} {
		if d.ReceiveDamage(100) || d.DmgStatus != want || d.PackStatus() != want {
			t.Fatalf("受損狀態=%d want %d", d.DmgStatus, want)
		}
	}
	if !d.ReceiveDamage(1000) || d.HP != 0 || !d.IsPassable() || d.PackStatus() != DoorActionDie {
		t.Fatal("摧毀後應可通行")
	}
	if d.ReceiveDamage(1) || d.Open() || d.Close() {
		t.Fatal("摧毀的門不再反應")
	}
	d.RepairGate()
	if d.Dead || d.HP != 600 || d.IsPassable() {
		t.Fatal("修復錯誤")
	}
	d.ReceiveDamage(1)
	if d.DmgStatus != 0 {
		t.Fatal("微量傷害不換外觀")
	}
	wall := &DoorInfo{}
	wall.RepairGate()
	wall.updateDmgStatus()
	if wall.ReceiveDamage(10) {
		t.Fatal("不可破壞的門")
	}
	slash, back := &DoorInfo{X: 10, Y: 20}, &DoorInfo{X: 10, Y: 20, Direction: 1}
	if slash.EntranceX() != 10 || slash.EntranceY() != 21 || back.EntranceX() != 9 || back.EntranceY() != 20 {
		t.Fatal("入口座標錯誤")
	}
}

func TestGameTime(t *testing.T) {
	t.Cleanup(func() { gameTimeOffsetSec.Store(0) })
	for _, hour := range []int{0, 5, 6, 16, 17, 23} {
		SetGameTimeOffset(hour)
		gt := GameTimeNow()
		// 對齊 3 秒邊界後分鐘可能剛好跨時，允許差一小時內
		if diff := (gt.Hour() - hour + 24) % 24; diff > 1 {
			t.Fatalf("目標 %d 時，實得 %d 時", hour, gt.Hour())
		}
		if gt.Seconds()%3 != 0 || gt.Minute() > 59 || gt.IsNight() != (gt.Hour() < 6 || gt.Hour() >= 17) {
			t.Fatalf("遊戲時間錯誤 %+v", gt)
		}
	}
}

func TestParty(t *testing.T) {
	m := NewPartyManager()
	party := m.CreateParty(1, 2, PartyTypeNormal)
	if !m.IsInParty(2) || !m.IsLeader(1) || m.IsLeader(2) || m.IsLeader(9) || m.GetParty(2) != party {
		t.Fatal("組隊查詢錯誤")
	}
	for id := int32(3); id <= MaxPartySize; id++ {
		if !m.AddMember(1, id) {
			t.Fatalf("成員 %d 加入失敗", id)
		}
	}
	if m.AddMember(1, 99) || m.AddMember(42, 99) {
		t.Fatal("滿員或不存在的隊伍不可加入")
	}
	if m.RemoveMember(3) != party || m.IsInParty(3) || slices.Contains(party.Members, 3) || m.RemoveMember(3) != nil {
		t.Fatal("離隊錯誤")
	}
	m.SetLeader(1, 2)
	m.SetLeader(99, 1)
	if !m.IsLeader(2) || m.GetParty(1) != party {
		t.Fatal("換隊長錯誤")
	}
	m.Dissolve(2)
	m.Dissolve(2)
	if m.IsInParty(1) || m.IsInParty(2) {
		t.Fatal("解散錯誤")
	}
	m.SetInvite(5, 1)
	if m.GetInvite(5) != 1 || m.GetInvite(5) != 0 {
		t.Fatal("邀請只能取一次")
	}
	m.SetInvite(5, 1)
	m.ClearInvite(5)
	if m.GetInvite(5) != 0 {
		t.Fatal("清除邀請錯誤")
	}
	m.playerParty[7] = 1234 // 索引殘留但隊伍不存在
	if m.RemoveMember(7) != nil {
		t.Fatal("應回傳 nil")
	}
}

func TestChatParty(t *testing.T) {
	m := NewChatPartyManager()
	party := m.CreateParty(1, 2)
	if m.GetParty(2) != party || m.GetParty(9) != nil || !m.IsInParty(1) || !m.IsLeader(1) || m.IsLeader(2) || m.IsLeader(9) {
		t.Fatal("聊天隊伍查詢錯誤")
	}
	for id := int32(3); id <= MaxChatPartySize; id++ {
		m.AddMember(1, id)
	}
	if m.AddMember(1, 99) || m.AddMember(42, 99) {
		t.Fatal("滿員不可加入")
	}
	names := m.MembersNameList(1, func(id int32) string { return map[int32]string{1: "甲", 2: "乙"}[id] })
	if strings.TrimSpace(names) != "甲 乙" || m.MembersNameList(42, nil) != "" {
		t.Fatalf("名單=%q", names)
	}
	if m.RemoveMember(3) != party || m.RemoveMember(3) != nil {
		t.Fatal("離隊錯誤")
	}
	m.playerParty[7] = 1234
	if m.RemoveMember(7) != nil {
		t.Fatal("應回傳 nil")
	}
	m.Dissolve(1)
	m.Dissolve(1)
	if m.IsInParty(1) {
		t.Fatal("解散錯誤")
	}
}

func TestHPPercent(t *testing.T) {
	for _, tt := range []struct {
		hp, max   int32
		ten, full byte
	}{{50, 100, 5, 50}, {200, 100, 10, 100}, {-1, 100, 0, 0}, {-50, 100, 0, 0}, {1, 0, 0, 0}} {
		if CalcPartyHP(tt.hp, tt.max) != tt.ten || CalcHPPercent(tt.hp, tt.max) != tt.full {
			t.Errorf("%+v → %d %d", tt, CalcPartyHP(tt.hp, tt.max), CalcHPPercent(tt.hp, tt.max))
		}
	}
}

func TestClan(t *testing.T) {
	m := NewClanManager()
	clan := &ClanInfo{ClanID: 1, ClanName: "Whale", LeaderID: 10, HasHouse: 5, Members: map[int32]*ClanMember{10: {CharID: 10}}}
	m.AddClan(clan)
	if m.GetClan(1) != clan || m.GetClanByName("whale") != clan || m.GetClanByName("none") != nil || !m.ClanNameExists("WHALE") {
		t.Fatal("血盟查詢錯誤")
	}
	m.AddMember(1, &ClanMember{CharID: 20})
	m.AddMember(9, &ClanMember{CharID: 30})
	if m.GetPlayerClanID(20) != 1 || clan.MemberCount() != 2 || m.ClanCount() != 1 || !m.IsLeader(10) || m.IsLeader(20) || m.IsLeader(99) {
		t.Fatal("成員錯誤")
	}
	if m.FindClanByHouse(5) != clan || m.FindClanByHouse(0) != nil || m.FindClanByHouse(6) != nil {
		t.Fatal("小屋查詢錯誤")
	}
	visited := 0
	m.ForEach(func(*ClanInfo) { visited++ })
	m.RemoveMember(1, 20)
	m.RemoveMember(9, 20)
	if visited != 1 || m.GetPlayerClanID(20) != 0 {
		t.Fatal("移除成員錯誤")
	}
	m.RemoveClan(1)
	m.RemoveClan(1)
	if m.ClanCount() != 0 || m.ClanNameExists("Whale") || m.GetPlayerClanID(10) != 0 {
		t.Fatal("解散血盟錯誤")
	}
}

func TestNpcHelpers(t *testing.T) {
	if NpcActionStatus(nil) != 0 || NpcActionStatus(&NpcInfo{}) != 0 {
		t.Fatal("一般狀態應為 0")
	}
	for status, want := range map[int]byte{NpcHiddenSink: 13, NpcHiddenFly: 4, NpcHiddenIce: 4, NpcHiddenShellman: 4, NpcHiddenKirtas: 0} {
		if got := NpcActionStatus(&NpcInfo{HiddenStatus: status}); got != want {
			t.Errorf("status %d → %d", status, got)
		}
	}
	if NpcActionStatus(&NpcInfo{HiddenStatus: NpcHiddenSink, HiddenActionStatus: 9}) != 9 {
		t.Error("自訂狀態應優先")
	}
	var missing *NpcInfo
	n := &NpcInfo{}
	if missing.CanReceiveDamageFrom(1) || !n.CanReceiveDamageFrom(1) || (&NpcInfo{WeaponRequired: 2}).CanReceiveDamageFrom(1) {
		t.Error("武器限制判斷錯誤")
	}
	n.RemoveDebuff(1)
	if n.HasDebuff(1) {
		t.Error("尚未施加")
	}
	n.AddDebuff(1, 10)
	if !n.HasDebuff(1) {
		t.Error("debuff 遺失")
	}
	n.RemoveDebuff(1)
	if n.HasDebuff(1) {
		t.Error("debuff 未移除")
	}
}

func TestQuestInstance(t *testing.T) {
	q := NewQuestInstance(1, 2, 3, 60, true, 100)
	if !q.HasTimeLimit() || NewQuestInstance(1, 2, 3, -1, false, 0).HasTimeLimit() || !q.Info || !q.ResetProcess {
		t.Fatal("預設值錯誤")
	}
	if !q.MarkScenePlayed("a") || q.MarkScenePlayed("a") || !q.MarkScenePlayed("") || !q.MarkScenePlayed("") {
		t.Fatal("劇本播放紀錄錯誤")
	}
	q.EnqueueSceneJobs(nil)
	if q.HasPendingSceneJobs() || q.PopFiredSceneJobs(1000) != nil {
		t.Fatal("應無台詞")
	}
	q.EnqueueSceneJobs([]SceneJob{{FireTick: 5, Text: "早"}, {FireTick: 9, Text: "晚"}})
	if fired := q.PopFiredSceneJobs(5); len(fired) != 1 || fired[0].Text != "早" || !q.HasPendingSceneJobs() {
		t.Fatalf("到期台詞錯誤 %v", fired)
	}
	if !q.MarkRoundSpawned(1) || q.MarkRoundSpawned(1) || !q.IsRoundSpawned(1) || q.IsRoundSpawned(2) {
		t.Fatal("輪次紀錄錯誤")
	}

	for _, c := range []struct {
		name        string
		add, remove func(int32) bool
		list        func() []int32
		count       func() int
	}{
		{"players", q.AddPlayer, q.RemovePlayer, q.Players, q.PlayerCount},
		{"npcs", q.AddNpc, q.RemoveNpc, q.Npcs, q.NpcCount},
	} {
		if !c.add(7) || c.add(7) || !c.add(8) || c.count() != 2 {
			t.Fatalf("%s 加入錯誤", c.name)
		}
		if !c.remove(7) || c.remove(7) || !slices.Equal(c.list(), []int32{8}) {
			t.Fatalf("%s 移除錯誤", c.name)
		}
	}
	if !q.AddAuxiliaryNpc(5) || q.AddAuxiliaryNpc(5) || !slices.Equal(q.AuxiliaryNpcs(), []int32{5}) || q.NpcCount() != 1 {
		t.Fatal("輔助 NPC 不計入戰鬥怪")
	}
	q.SetVar("k", 3)
	if q.GetVar("k") != 3 || q.GetVar("none") != nil {
		t.Fatal("變數錯誤")
	}
}

type fakeMap struct{ allow func(x, y int32) bool }

func (m fakeMap) IsInMap(_ int16, x, y int32) bool         { return m.allow(x, y) }
func (m fakeMap) IsPassablePoint(int16, int32, int32) bool { return true }

func TestTraps(t *testing.T) {
	trapData := &data.TrapData{
		Templates: map[int32]*data.TrapTemplate{1: {}},
		Spawns: []data.TrapSpawn{
			{TrapID: 1, MapID: 4, X: 100, Y: 100, Count: 1, Span: 10000},
			{TrapID: 1, MapID: 4, X: 100, Y: 100, Count: 1},
			{TrapID: 1, MapID: 4, X: 200, Y: 200, RndX: 3, RndY: 3, Count: 2, Span: 1},
			{TrapID: 9, MapID: 4, Count: 5}, // 範本不存在
		},
	}
	mgr := NewTrapManager(trapData, fakeMap{func(int32, int32) bool { return true }})
	if mgr.Count() != 4 || mgr.TileCount() == 0 || len(mgr.GetTrapsAt(100, 100, 4)) != 2 || mgr.GetTrapsAt(1, 1, 4) != nil {
		t.Fatalf("陷阱數=%d", mgr.Count())
	}
	for _, trap := range mgr.GetTrapsInScreen(200, 200, 4) {
		if chebyshevDistance32(trap.X, trap.Y, 200, 200) > 3 {
			t.Fatalf("隨機位置超出範圍 %d,%d", trap.X, trap.Y)
		}
	}

	timed, once := mgr.GetTrapsAt(100, 100, 4)[0], mgr.GetTrapsAt(100, 100, 4)[1]
	if timed.SpanSec == 0 {
		timed, once = once, timed
	}
	mgr.DisableTrap(timed)
	mgr.DisableTrap(once)
	if mgr.GetTrapsAt(100, 100, 4) != nil {
		t.Fatal("觸發後不應再生效")
	}
	mgr.ProcessRespawns(time.Now())
	if timed.Alive {
		t.Fatal("時間未到不重生")
	}
	mgr.ProcessRespawns(time.Now().Add(time.Hour))
	mgr.ProcessRespawns(time.Now().Add(time.Hour))
	if !timed.Alive || once.Alive {
		t.Fatal("只有可重生的陷阱會回來")
	}

	// 找不到合法位置時退回原點
	blocked := NewTrapManager(trapData, fakeMap{func(int32, int32) bool { return false }})
	if len(blocked.GetTrapsAt(200, 200, 4)) != 2 {
		t.Fatal("應退回生成點")
	}
	var nilMgr *TrapManager
	if nilMgr.GetTrapsInScreen(0, 0, 0) != nil {
		t.Fatal("nil 管理器")
	}
	for _, tt := range []struct {
		dx, dy int32
		want   bool
	}{{18, 0, true}, {10, -9, true}, {10, 9, false}, {19, 1, false}, {19, 0, false}, {0, 19, false}} {
		if got := trapInScreenLikeJava(100, 100, 100+tt.dx, 100+tt.dy); got != tt.want {
			t.Errorf("偏移 %d,%d → %v", tt.dx, tt.dy, got)
		}
	}
}
