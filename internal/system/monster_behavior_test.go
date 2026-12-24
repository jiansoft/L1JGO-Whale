package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

func TestNpcAttacksOnSight(t *testing.T) {
	passive := world.NpcInfo{}
	agro := world.NpcInfo{Agro: true}
	polyHunter := world.NpcInfo{Agro: true, Behavior: world.NpcBehavior{AttacksPoly: true}}
	seer := world.NpcInfo{Agro: true, Behavior: world.NpcBehavior{SeesInvisible: true}}
	picky := world.NpcInfo{Behavior: world.NpcBehavior{AttacksGfx: []int32{0, 4, 3000}}}
	arena := world.NpcInfo{MapID: 88}
	docile := world.NpcInfo{MapID: 88, Docile: true}
	balrog := world.NpcInfo{Agro: true, Behavior: world.NpcBehavior{AttacksPoly: true, Karma: -10}}
	yahee := world.NpcInfo{Agro: true, Behavior: world.NpcBehavior{AttacksPoly: true, Karma: 10}}
	abandoned := world.NpcInfo{NpcID: npcAbandonedA, Agro: true, Behavior: world.NpcBehavior{AttacksPoly: true}}
	kurtz := world.NpcInfo{NpcID: npcKurtz}

	knight := world.PlayerInfo{ClassType: 1, ClassID: 61}
	with := func(change func(*world.PlayerInfo)) *world.PlayerInfo {
		p := knight
		change(&p)
		return &p
	}
	poly := with(func(p *world.PlayerInfo) { p.TempCharGfx = 95 })
	hidden := with(func(p *world.PlayerInfo) { p.Invisible = true })
	for _, tt := range []struct {
		name string
		npc  world.NpcInfo
		p    *world.PlayerInfo
		want bool
	}{
		{"被動怪物看到一般玩家", passive, &knight, false},
		{"被動怪物看到邪惡玩家", passive, with(func(p *world.PlayerInfo) { p.Lawful = -1001 }), true},
		{"被動怪物看到正義值剛好 -1000", passive, with(func(p *world.PlayerInfo) { p.Lawful = -1000 }), false},
		{"主動怪物看到一般玩家", agro, &knight, true},
		{"主動怪物不理變身的玩家", agro, poly, false},
		{"主動怪物會打變身的玩家", polyHunter, poly, true},
		{"看不到隱身", agro, hidden, false},
		{"看得到隱身", seer, hidden, true},
		{"只打王族與黑妖，遇到騎士", picky, &knight, false},
		{"只打王族與黑妖，遇到王族", picky, with(func(p *world.PlayerInfo) { p.ClassType, p.ClassID = 0, 1 }), true},
		{"只打王族與黑妖，遇到黑妖", picky, with(func(p *world.PlayerInfo) { p.ClassType, p.ClassID = 4, 2796 }), true},
		{"指定外型", picky, with(func(p *world.PlayerInfo) { p.TempCharGfx = 3000 }), true},
		{"競技場裡的怪物打所有人", arena, poly, true},
		{"門衛不打人", docile, poly, false},
		{"炎魔的怪物不打炎魔友好的玩家", balrog, with(func(p *world.PlayerInfo) { p.Karma = 10000 }), false},
		{"炎魔的怪物打火焰之影友好的玩家", balrog, with(func(p *world.PlayerInfo) { p.Karma = -10000 }), true},
		{"炎魔的怪物不打任務變身", balrog, with(func(p *world.PlayerInfo) { p.TempCharGfx = gfxBalrogAlly }), false},
		{"火焰之影的怪物不打友好的玩家", yahee, with(func(p *world.PlayerInfo) { p.Karma = -10000 }), false},
		{"火焰之影的怪物不打任務變身", yahee, with(func(p *world.PlayerInfo) { p.TempCharGfx = gfxYaheeAlly }), false},
		{"被拋棄的魔族不打任務變身", abandoned, with(func(p *world.PlayerInfo) { p.TempCharGfx = gfxYaheeAlly }), false},
		{"被拋棄的魔族打其他變身", abandoned, with(func(p *world.PlayerInfo) { p.TempCharGfx = gfxBalrogAlly }), true},
		{"克特不理騎士", kurtz, &knight, false},
		{"克特打變身的騎士", kurtz, poly, true},
		{"克特打黑妖", kurtz, with(func(p *world.PlayerInfo) { p.ClassType = 4 }), true},
	} {
		if got := npcAttacksOnSight(&tt.npc, tt.p); got != tt.want {
			t.Errorf("%s：%v，應為 %v", tt.name, got, tt.want)
		}
	}
}

// 看得到隱身的怪物會鎖定並一直追著隱身的玩家。
func TestMonsterSeesInvisiblePlayer(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	p.Invisible = true
	mob := w.npc(t, 45008, p.X+2, p.Y)
	mob.Agro, mob.Behavior = true, world.NpcBehavior{}
	if w.tick(2); mob.AggroTarget != 0 {
		t.Fatal("看不到隱身的怪物不應鎖定")
	}
	mob.Behavior.SeesInvisible = true
	if w.tick(2); mob.AggroTarget != p.SessionID {
		t.Fatal("看得到隱身的怪物應該鎖定")
	}
	if !w.npcAI.npcCanKeepTargetLikeJava(mob, p) {
		t.Error("應繼續追著隱身的玩家")
	}
}

func TestMonsterTransformsWhenKilled(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	const first, second = 45448, 45843 // 拉斯塔巴德調教師 → 受詛咒的黑暗妖精鬥士
	mob := w.npc(t, first, p.X+1, p.Y)
	mob.RespawnDelay = 60
	mob.MobSkillUseCounts = map[int]int{1: 1}
	mob.PolyOriginalGfxID = 5
	AddHate(mob, p.SessionID, mob.MaxHP)
	kill := func() {
		mob.HP = 0
		w.combat.HandleNpcDeath(mob, p, w.deps.World.GetNearbyPlayers(p.X, p.Y, p.MapID, 0))
	}
	exp := p.Exp
	w.drain()
	kill()
	if mob.Dead || mob.NpcID != second || mob.HP != mob.MaxHP || mob.HP <= 0 || mob.AggroTarget != p.SessionID {
		t.Fatalf("應該變身並繼續戰鬥 %+v", mob)
	}
	if p.Exp != exp || mob.MobSkillUseCounts != nil || mob.PolyOriginalGfxID != 0 {
		t.Errorf("變身不給經驗、技能次數重算：exp %d→%d", exp, p.Exp)
	}
	packets := drainSkillTestPackets(p.Session)
	if !hasSkillEffectPacket(packets, mob.ID, 5306) || !hasOpcodePacket(packets, packet.S_OPCODE_POLY) || !hasOpcodePacket(packets, packet.S_OPCODE_PUT_OBJECT) {
		t.Error("沒有通知玩家怪物變身")
	}
	if kill(); !mob.Dead || p.Exp == exp {
		t.Fatalf("第二次打倒應該死亡並給經驗：dead=%v exp %d→%d", mob.Dead, exp, p.Exp)
	}
	mob.DeleteTimer, mob.RespawnTimer = 0, 1
	NewNpcRespawnSystem(w.deps.World, w.deps.MapData, w.deps).Update(200 * time.Millisecond)
	if mob.Dead || mob.NpcID != first || mob.GfxID != w.deps.Npcs.Get(first).GfxID {
		t.Errorf("重生要變回原本的怪物 %+v", mob)
	}

	mob.Behavior.TransformID = 1 // 不存在的怪物
	if kill(); !mob.Dead {
		t.Error("找不到變身對象就直接死亡")
	}
}

func TestDoppelgangerMimicsTarget(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	p.ClassID, p.ClassType, p.AC = 61, 1, -200
	mob := w.npc(t, 45189, p.X+1, p.Y)
	tmpl := w.deps.Npcs.Get(45189)
	mob.AggroTarget = p.SessionID
	w.npcAI.updateMimic(mob, p)
	if !mob.Mimicking || mob.NameID != p.Name || mob.GfxID != 61 || mob.WeaponStatus != data.ActSwordWalk || mob.Name != tmpl.Name {
		t.Fatalf("應該變成玩家的樣子 %+v", mob)
	}
	if packets := drainSkillTestPackets(p.Session); !hasOpcodePacket(packets, packet.S_OPCODE_CHANGENAME) || !hasOpcodePacket(packets, packet.S_OPCODE_POLY) {
		t.Error("沒有通知玩家外型改變")
	}
	w.npcAI.updateMimic(mob, p)
	if len(drainSkillTestPackets(p.Session)) != 0 {
		t.Error("已經變過就不要一直送")
	}
	w.npcAI.updateMimic(mob, nil)
	if mob.Mimicking || mob.NameID != tmpl.NameID || mob.GfxID != tmpl.GfxID {
		t.Errorf("沒有目標要變回來 %+v", mob)
	}
	p.ClassType = classIllusion
	if w.npcAI.updateMimic(mob, p); mob.WeaponStatus != data.ActAxeWalk {
		t.Error("幻術師拿斧頭")
	}
	// 模仿中被打倒，重生後是原本的樣子
	mob.RespawnDelay = 60
	mob.HP = 0
	w.combat.HandleNpcDeath(mob, p, nil)
	mob.DeleteTimer, mob.RespawnTimer = 0, 1
	NewNpcRespawnSystem(w.deps.World, w.deps.MapData, w.deps).Update(200 * time.Millisecond)
	if mob.Mimicking || mob.GfxID != tmpl.GfxID {
		t.Errorf("重生後還是玩家的樣子 %+v", mob)
	}
	mob.NpcID, mob.Mimicking = 1, true // 沒有模板就維持現狀
	if w.npcAI.updateMimic(mob, nil); !mob.Mimicking {
		t.Error("沒有模板無法變回來")
	}
}

func TestMonsterTeleportsToTarget(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	mob := w.npc(t, 45393, p.X, p.Y) // 思克巴
	place := func(dist int32) {
		w.deps.MapData.SetImpassable(mob.MapID, mob.X, mob.Y, false)
		w.deps.World.UpdateNpcPosition(mob.ID, p.X+dist, p.Y, 0)
		mob.MoveTimer, mob.AttackTimer, mob.MP = 0, 0, 100
	}
	jump := func() bool { return w.npcAI.npcTeleportToTarget(mob, p.X, p.Y) }

	for _, dist := range []int32{1, 3, 15} {
		if place(dist); jump() {
			t.Errorf("距離 %d 不應瞬移", dist)
		}
	}
	place(5)
	w.drain()
	if !jump() || chebyshev(mob.X, mob.Y, p.X, p.Y) != 1 || mob.MP != 90 || mob.MoveTimer == 0 {
		t.Fatalf("第一次應瞬移到身邊：(%d,%d) mp=%d", mob.X-p.X, mob.Y-p.Y, mob.MP)
	}
	if packets := drainSkillTestPackets(p.Session); !hasSkillEffectPacket(packets, mob.ID, npcTeleportGfx) || !hasOpcodePacket(packets, packet.S_OPCODE_PUT_OBJECT) {
		t.Error("沒有通知玩家怪物瞬移")
	}
	jumps := func(dist, mp int32) (n int) {
		for range 300 {
			place(dist)
			mob.MP = mp
			if jump() {
				n++
			}
			w.drain()
		}
		return n
	}
	if n := jumps(5, 100); n != 0 {
		t.Errorf("用過第一次之後，5 格內不應再瞬移，跳了 %d 次", n)
	}
	if n := jumps(10, 9); n != 0 {
		t.Errorf("魔力不夠不應瞬移，跳了 %d 次", n)
	}
	if n := jumps(10, 100); n < 25 || n > 100 {
		t.Errorf("10 格約兩成機率，300 次跳了 %d 次", n)
	}
	// 接進 AI：追目標時會瞬移
	place(8)
	mob.Teleported, mob.AggroTarget = false, p.SessionID
	AddHate(mob, p.SessionID, 1)
	if w.tick(1); chebyshev(mob.X, mob.Y, p.X, p.Y) != 1 {
		t.Error("AI 沒有讓怪物瞬移")
	}
	// 目標四周都站不下就留在原地
	place(8)
	mob.Teleported = false
	for h := range 8 {
		w.deps.MapData.SetImpassable(p.MapID, p.X+npcHeadingDX[h], p.Y+npcHeadingDY[h], true)
	}
	if jump() {
		t.Error("沒有空位不應瞬移")
	}
	for h := range 8 {
		w.deps.MapData.SetImpassable(p.MapID, p.X+npcHeadingDX[h], p.Y+npcHeadingDY[h], false)
	}
}

func TestMonsterPicksUpItems(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	p.X -= 3
	ws := w.deps.World
	mob := w.npc(t, 45008, p.X+3, p.Y)
	mob.Agro, mob.Behavior = false, world.NpcBehavior{PicksUpItems: true}
	// 以出生點為準：怪物會先隨機走一步，跟著牠放可能會放到走不上去的格子
	drop := func(itemID, dx int32) *world.GroundItem {
		g := &world.GroundItem{ID: world.NextGroundItemID(), ItemID: itemID, Count: 1, EnchantLvl: 7, X: mob.SpawnX + dx, Y: mob.SpawnY, MapID: mob.MapID, TTL: 100}
		ws.AddGroundItem(g)
		return g
	}
	house := drop(1, 1)
	house.NoExpire = true
	if w.tick(3); mob.PickupID != 0 {
		t.Fatal("不會消失的道具（血盟小屋、元素石）不能撿")
	}
	ws.RemoveGroundItem(house.ID)

	sword := drop(4, 3)
	w.tick(40)
	if ws.GetGroundItem(sword.ID) != nil || len(mob.Held) != 1 || mob.PickupID != 0 {
		t.Fatalf("怪物應該走過去撿走：位置差 %d，%+v", mob.X-sword.X, mob.Held)
	}
	mob.HP = 0
	w.combat.HandleNpcDeath(mob, p, ws.GetNearbyPlayers(p.X, p.Y, p.MapID, 0))
	back := ws.GetGroundItem(sword.ID)
	if back != sword || back.EnchantLvl != 7 || back.X != mob.X || back.TTL != groundItemTTL(w.deps) || mob.Held != nil {
		t.Fatalf("打倒後要原封不動掉回地上 %+v", back)
	}
	if !hasOpcodePacket(drainSkillTestPackets(p.Session), packet.S_OPCODE_PUT_OBJECT) {
		t.Error("沒有顯示掉回地上的道具")
	}
	ws.RemoveGroundItem(sword.ID)

	// 會消化的怪物：時間到就沒了
	slime := w.npc(t, 45060, p.X+4, p.Y)
	slime.Agro, slime.Behavior = false, world.NpcBehavior{PicksUpItems: true, DigestTicks: 3}
	food := &world.GroundItem{ID: world.NextGroundItemID(), ItemID: 40001, Count: 1, X: slime.X, Y: slime.Y, MapID: slime.MapID, TTL: 100}
	ws.AddGroundItem(food)
	if w.tick(1); len(slime.Held) != 1 {
		t.Fatal("腳下的道具應該直接撿走")
	}
	w.tick(3)
	slime.HP = 0
	w.combat.HandleNpcDeath(slime, p, nil)
	if len(slime.Held) != 0 || ws.GetGroundItem(food.ID) != nil {
		t.Error("消化掉的道具不應該再出現")
	}
}

// 怪物把配方材料撿走也會在體內變成成品；走不到的道具會放棄。
func TestMonsterPickupRefinesAndGivesUp(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	pumpkin := w.npc(t, 45166, p.X+4, p.Y)
	pumpkin.Agro, pumpkin.Behavior = false, world.NpcBehavior{PicksUpItems: true}
	add := func(npc *world.NpcInfo, itemID, dx int32) *world.GroundItem {
		g := &world.GroundItem{ID: world.NextGroundItemID(), ItemID: itemID, Count: 1, X: npc.X + dx, Y: npc.Y, MapID: npc.MapID, TTL: 100}
		w.deps.World.AddGroundItem(g)
		return g
	}
	add(pumpkin, 40725, 0)
	if w.tick(1); pumpkin.Fed[40726] != 1 || len(pumpkin.Held) != 0 {
		t.Errorf("撿走材料應變成成品：%v", pumpkin.Fed)
	}

	far := add(pumpkin, 4, 5)
	pumpkin.PickupID, pumpkin.PickupSteps, pumpkin.MoveTimer = far.ID, 1, 0
	if !w.npcAI.tickNpcPickup(pumpkin) || pumpkin.PickupID != 0 {
		t.Error("走完步數還沒到就放棄")
	}
	pumpkin.PickupID, pumpkin.MoveTimer = far.ID, 3
	if !w.npcAI.tickNpcPickup(pumpkin) {
		t.Error("正在走過去時不要閒逛")
	}
	far.X += 100
	pumpkin.MoveTimer = 0
	if w.npcAI.tickNpcPickup(pumpkin) || pumpkin.PickupID != 0 {
		t.Error("道具太遠就不撿")
	}
	pumpkin.MoveSpeed = 0
	far.X = pumpkin.X
	if w.npcAI.tickNpcPickup(pumpkin) {
		t.Error("不會移動的怪物不撿道具")
	}
	w.deps.Log = nil
	w.npcAI.logHeldItem("", pumpkin, far)
}

// 有二段加速的怪物進入視野時要告訴客戶端。
func TestBraveMonsterPack(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for id, want := range map[int32]bool{45672: true, 45008: false} {
		w.drain()
		sendNpcPack(p.Session, w.npc(t, id, p.X+1, p.Y))
		if got := hasOpcodePacket(drainSkillTestPackets(p.Session), packet.S_OPCODE_SKILLBRAVE); got != want {
			t.Errorf("怪物 %d 二段加速封包 %v，應為 %v", id, got, want)
		}
	}
}
