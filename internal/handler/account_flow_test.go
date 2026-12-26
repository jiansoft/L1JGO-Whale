package handler_test

// 帳號與角色資料：登入、建角、進入世界、切換角色存檔、刪角。

import (
	"bytes"
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/system"
	"github.com/l1jgo/server/internal/world"
)

func accountDeps(t *testing.T) *handler.Deps {
	t.Helper()
	deps := newServerDeps(t)
	deps.Config.Character.DefaultSlots = 4
	deps.BeginnerItems = must[*data.BeginnerItemTable](t)(data.LoadBeginnerItemTable("../../data/yaml/beginner_items.yaml", deps.Items))
	return deps
}

// login 以指定帳密登入並回傳連線。
func login(t *testing.T, deps *handler.Deps, id uint64, account, password string) *l1net.Session {
	t.Helper()
	sess := newSession(t, id)
	sess.SetState(packet.StateVersionOK)
	handler.HandleAuthDirect(sess, request(account, password), deps)
	return sess
}

func createHero(t *testing.T, deps *handler.Deps, sess *l1net.Session, name string) {
	t.Helper()
	d := deps.Scripting.GetCharCreateData(1)
	stats := []int{d.BaseSTR, d.BaseDEX, d.BaseCON, d.BaseWIS, d.BaseCHA, d.BaseINT}
	left := 75
	for _, v := range stats {
		left -= v
	}
	values := []any{name, byte(1), byte(0)}
	for _, v := range stats {
		add := min(left, d.BonusAmount)
		left -= add
		values = append(values, byte(v+add))
	}
	handler.HandleCreateChar(sess, request(values...), deps)
	drain(sess)
}

func TestLoginResults(t *testing.T) {
	deps := accountDeps(t)
	ctx := t.Context()

	if s := login(t, deps, 1, "nobody", "pw"); s.AccountName != "" {
		t.Fatal("未開放自動建帳號時不應登入")
	}
	deps.Config.Character.AutoCreateAccounts = true
	first := login(t, deps, 2, "NewUser", "secret-1")
	if first.AccountName != "newuser" || first.State() != packet.StateAuthenticated {
		t.Fatalf("自動建帳號 %q %v", first.AccountName, first.State())
	}
	if s := login(t, deps, 3, "newuser", "secret-1"); s.AccountName != "" {
		t.Fatal("同帳號在線上時不應再登入")
	}
	if err := deps.AccountRepo.SetOnline(ctx, "newuser", false); err != nil {
		t.Fatal(err)
	}
	if s := login(t, deps, 4, "newuser", "wrong"); s.AccountName != "" {
		t.Fatal("密碼錯誤不應登入")
	}

	// BeanFun 入口：登入、重新要角色列表、登出
	sess := newSession(t, 5)
	handler.HandleAuthBeanFun(sess, request(byte(0x0b)), deps)
	handler.HandleAuthBeanFun(sess, request(byte(0x06), "newuser", "wrong"), deps)
	if sess.AccountName != "" {
		t.Fatal("密碼錯誤不應登入")
	}
	handler.HandleAuthBeanFun(sess, request(byte(0x06), "newuser", "secret-1"), deps)
	if sess.AccountName != "newuser" {
		t.Fatal("應登入成功")
	}
	drain(sess)
	handler.HandleAuthBeanFun(sess, request(byte(0x0b)), deps)
	if len(drain(sess)) == 0 {
		t.Fatal("應回傳角色列表")
	}
	handler.HandleAuthBeanFun(sess, request(byte(0x1c)), deps)
}

// TestCharacterDataSurvivesRoundTrip 切換角色後重新進入，道具、金幣、裝備必須原樣還在。
func TestCharacterDataSurvivesRoundTrip(t *testing.T) {
	deps := accountDeps(t)
	deps.Config.Character.AutoCreateAccounts = true
	sess := login(t, deps, 1, "keeper", "secret-1")
	createHero(t, deps, sess, "勇者")

	enter := func() *world.PlayerInfo {
		t.Helper()
		handler.HandleEnterWorld(sess, request("勇者"), deps)
		drain(sess)
		p := deps.World.GetBySession(sess.ID)
		if p == nil {
			t.Fatal("進入世界失敗")
		}
		return p
	}
	leave := func() {
		handler.HandleChangeChar(sess, request(), deps)
		drain(sess)
		if deps.World.GetBySession(sess.ID) != nil || sess.State() != packet.StateAuthenticated {
			t.Fatal("應回到角色選單")
		}
	}

	p := enter()
	give(t, deps, p, world.AdenaItemID, 123456)
	potion := give(t, deps, p, 40010, 7)
	sword := give(t, deps, p, 35, 1)
	sword.EnchantLvl, sword.Bless, sword.Identified = 7, 0, true
	handler.HandleUseItem(sess, request(sword.ObjectID), deps)
	drain(sess)
	if !sword.Equipped {
		t.Fatal("應裝備上武器")
	}
	p.Bookmarks = []world.Bookmark{{ID: 1, Name: "家", X: 33000, Y: 33001, MapID: 4}}
	p.KnownSpells = []int32{1, 2, 46202, 46203, 45} // 舊版技能書教錯的極道落雷與地裂術，登入時要換回來
	p.PKCount = 3
	p.PartnerID = 4242
	count := len(p.Inv.Items)
	gold := total(p, world.AdenaItemID)
	leave()

	p = enter()
	got := p.Inv.FindByObjectID(sword.ObjectID)
	if got == nil || !got.Equipped || got.EnchantLvl != 7 || p.Equip.Weapon() != got {
		t.Fatalf("武器狀態 %+v", got)
	}
	if total(p, world.AdenaItemID) != gold || len(p.Inv.Items) != count {
		t.Fatalf("金幣 %d/%d 道具 %d/%d", total(p, world.AdenaItemID), gold, len(p.Inv.Items), count)
	}
	if it := p.Inv.FindByObjectID(potion.ObjectID); it == nil || it.Count != 7 {
		t.Fatalf("藥水 %+v", it)
	}
	if len(p.Bookmarks) != 1 || !slices.Equal(p.KnownSpells, []int32{1, 2, 34, 45}) || p.PKCount != 3 || p.PartnerID != 4242 {
		t.Fatalf("書籤=%d 魔法=%v PK=%d 配偶=%d", len(p.Bookmarks), p.KnownSpells, p.PKCount, p.PartnerID)
	}
	leave()
}

func TestDeleteCharacter(t *testing.T) {
	deps := accountDeps(t)
	deps.Config.Character.AutoCreateAccounts = true
	deps.Config.Character.Delete7Days, deps.Config.Character.Delete7DaysMinLevel = true, 5
	mine := login(t, deps, 1, "mine", "secret-1")
	theirs := login(t, deps, 2, "theirs", "secret-1")
	createHero(t, deps, mine, "新手")
	createHero(t, deps, mine, "老手")
	createHero(t, deps, mine, "盟主")
	row := func(name string) bool {
		t.Helper()
		c, err := deps.CharRepo.LoadByName(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		return c != nil
	}

	handler.HandleDeleteChar(theirs, request("新手"), deps)
	handler.HandleDeleteChar(mine, request("不存在"), deps)
	if !row("新手") {
		t.Fatal("不可刪除別人的角色")
	}
	handler.HandleDeleteChar(mine, request("新手"), deps)
	if row("新手") {
		t.Fatal("低等級角色應立即刪除")
	}

	veteran, err := deps.CharRepo.LoadByName(t.Context(), "老手")
	if err != nil {
		t.Fatal(err)
	}
	veteran.Level = 50
	if err := deps.CharRepo.SaveCharacter(t.Context(), veteran); err != nil {
		t.Fatal(err)
	}
	drain(mine)
	// 按一次延後刪除，角色仍在清單上（職業代號加 32）；再按一次取消
	shown := func() (class int) {
		t.Helper()
		drain(mine)
		handler.HandleAuthBeanFun(mine, request(byte(0x0b)), deps) // 重新送角色清單
		for _, p := range drain(mine) {
			if r := packet.NewReader(p); p[0] == packet.S_OPCODE_CHARACTER_INFO && r.ReadS() == "老手" {
				r.ReadS() // 血盟名稱
				return int(r.ReadC())
			}
		}
		return -1
	}
	class := shown()
	for i, want := range []struct {
		class    int
		loadable bool
	}{{class + 32, false}, {class, true}, {class + 32, false}} {
		handler.HandleDeleteChar(mine, request("老手"), deps)
		if packets := drain(mine); len(packets) == 0 || !bytes.Contains(packets[0], []byte{0x51}) {
			t.Fatal("高等級角色應延後刪除")
		}
		if got := shown(); got != want.class || row("老手") != want.loadable {
			t.Fatalf("第 %d 次：清單上的職業代號 %d，可進入遊戲 %t，應為 %+v", i+1, got, row("老手"), want)
		}
	}

	leader, err := deps.CharRepo.LoadByName(t.Context(), "盟主")
	if err != nil {
		t.Fatal(err)
	}
	leader.ClanID = 77
	if err := deps.CharRepo.SaveCharacter(t.Context(), leader); err != nil {
		t.Fatal(err)
	}
	deps.World.Clans.AddClan(&world.ClanInfo{ClanID: 77, LeaderID: leader.ID, Members: map[int32]*world.ClanMember{}})
	handler.HandleDeleteChar(mine, request("盟主"), deps)
	if !row("盟主") {
		t.Fatal("盟主不可直接刪角")
	}
}

// 血盟成員可以刪角，資料庫與記憶體的名單都要移除；等待期滿的也一樣。
func TestDeleteClanMembers(t *testing.T) {
	deps := accountDeps(t)
	db := newFlowDB(t)
	deps.CharRepo, deps.AccountRepo, deps.ItemRepo = persist.NewCharacterRepo(db), persist.NewAccountRepo(db), persist.NewItemRepo(db)
	deps.Config.Character.AutoCreateAccounts = true
	sess := login(t, deps, 1, "clanacc", "secret-1")
	clans := persist.NewClanRepo(db)
	ids := map[string]int32{}
	for _, name := range []string{"刪盟主", "刪盟員", "刪期滿"} {
		createHero(t, deps, sess, name)
		c := must[*persist.CharacterRow](t)(deps.CharRepo.LoadByName(t.Context(), name))
		ids[name] = c.ID
	}
	clanID := must[int32](t)(clans.CreateClan(t.Context(), ids["刪盟主"], "刪盟主", "刪角盟", 0))
	clan := &world.ClanInfo{ClanID: clanID, ClanName: "刪角盟", LeaderID: ids["刪盟主"], Members: map[int32]*world.ClanMember{}}
	for name, id := range ids {
		clan.Members[id] = &world.ClanMember{CharID: id, CharName: name}
		if name != "刪盟主" {
			if err := clans.AddMember(t.Context(), clanID, "刪角盟", id, name, 1); err != nil {
				t.Fatal(err)
			}
		}
	}
	deps.World.Clans.AddClan(clan)

	drain(sess)
	handler.HandleDeleteChar(sess, request("刪盟員"), deps)
	if packets := drain(sess); len(packets) == 0 || packets[0][0] != packet.S_OPCODE_DELETE_CHAR_OK {
		t.Fatal("血盟成員應能刪除角色")
	}
	deps.Config.Character.Delete7Days, deps.Config.Character.Delete7DaysMinLevel = true, 1
	handler.HandleDeleteChar(sess, request("刪期滿"), deps)
	if len(clan.Members) != 2 {
		t.Fatalf("等待刪除的還留在血盟，名單 %d 人", len(clan.Members))
	}
	if _, err := db.Pool.Exec(t.Context(), `UPDATE characters SET deleted_at = NOW() WHERE name = '刪期滿'`); err != nil {
		t.Fatal(err)
	}
	handler.HandleAuthBeanFun(sess, request(byte(0x0b)), deps)
	if len(clan.Members) != 1 || deps.World.Clans.GetPlayerClanID(ids["刪期滿"]) != 0 || must[bool](t)(deps.CharRepo.NameExists(t.Context(), "刪期滿")) {
		t.Fatalf("期滿後要離開血盟並刪除，名單 %d 人", len(clan.Members))
	}
}

// TestBuffsSurviveRoundTrip buff 連同能力值加成、加速、藥水與變身狀態一起保存；
// 存檔的能力值是基礎值，反覆登入不會越疊越高。
func TestBuffsSurviveRoundTrip(t *testing.T) {
	deps := accountDeps(t)
	deps.Config.Character.AutoCreateAccounts = true
	deps.Skill = system.NewSkillSystem(deps)
	deps.BuffIcons = must[*data.BuffIconTable](t)(data.LoadBuffIconTable("../../data/yaml/buff_icon_map.yaml"))
	sess := login(t, deps, 1, "buffer", "secret-1")
	createHero(t, deps, sess, "增益")

	enter := func() *world.PlayerInfo {
		t.Helper()
		handler.HandleEnterWorld(sess, request("增益"), deps)
		drain(sess)
		p := deps.World.GetBySession(sess.ID)
		if p == nil {
			t.Fatal("進入世界失敗")
		}
		return p
	}
	leave := func() {
		handler.HandleChangeChar(sess, request(), deps)
		drain(sess)
	}

	p := enter()
	baseStr, baseSP := p.Str, p.SP
	for _, b := range []*world.ActiveBuff{
		{SkillID: 42, TicksLeft: 500, DeltaStr: 5},
		{SkillID: 43, TicksLeft: 500, SetMoveSpeed: 1},
		{SkillID: handler.SkillStatusWisdomPotion, TicksLeft: 500, DeltaSP: 2},
		{SkillID: handler.SkillShapeChange, TicksLeft: 500},
	} {
		p.AddBuff(b)
		deps.Skill.ApplyBuffStats(p, b)
	}
	p.PolyID, p.TempCharGfx = 240, 240
	leave()

	for round := range 2 {
		p = enter()
		if len(p.ActiveBuffs) != 4 || p.Str != baseStr+5 || p.SP != baseSP+2 {
			t.Fatalf("第 %d 次登入：buff %d 力量 %d/%d SP %d/%d", round+1, len(p.ActiveBuffs), p.Str, baseStr, p.SP, baseSP)
		}
		if p.MoveSpeed != 1 || p.HasteTicks == 0 || p.WisdomSP != 2 || p.PolyID != 240 {
			t.Fatalf("加速 %d 藥水 %d 變身 %d", p.MoveSpeed, p.WisdomSP, p.PolyID)
		}
		leave()
	}

	// buff 全部結束後登出，下次登入不得復活
	p = enter()
	for id := range p.ActiveBuffs {
		p.ActiveBuffs[id].TicksLeft = 0
		delete(p.ActiveBuffs, id)
	}
	p.Str, p.SP, p.PolyID = baseStr, baseSP, 0
	leave()
	if p = enter(); len(p.ActiveBuffs) != 0 || p.Str != baseStr {
		t.Fatalf("buff %d 力量 %d/%d", len(p.ActiveBuffs), p.Str, baseStr)
	}
	leave()
}
