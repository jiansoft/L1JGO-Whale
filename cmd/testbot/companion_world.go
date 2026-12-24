package main

import (
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// mode 是主人交代的行動方式。
type mode int

const (
	modeFree   mode = iota // 自由活動
	modeFollow             // 跟著主人，幫忙打主人的目標
	modeStay               // 留在原地
)

// actor 是畫面內的一個玩家、怪物或 NPC。
type actor struct {
	at      point
	heading byte
	name    string
	level   byte
	player  bool
	monster bool
}

// bagItem 是背包裡的一件道具。
type bagItem struct {
	id       int32
	name     string
	gfx      uint16 // 背包圖示
	use      byte
	count    int32
	enchant  int
	equipped bool
	gift     bool           // 主人給的，不會自己換掉或賣掉
	info     *data.ItemInfo // 認不出來時是 nil
}

// task 是排好時間要送出的封包；說話與回答都先排隊，由 live 統一送出。
type task struct {
	at  time.Time
	pkt *packet.Writer
}

// companion 是一個陪玩機器人：一個 goroutine 收封包更新狀況，live 決定動作並負責所有送出。
type companion struct {
	*TestClient
	crew  *crew
	class int

	tasksMu sync.Mutex // 只保護 tasks；其他機器人也會排進來，拿著它時不可以再拿 mu
	tasks   []task

	mu      sync.Mutex
	entered bool
	held    bool // 麻痺、暈眩或被固定，送出移動也沒用
	id      int32
	mapID   int16
	at      point
	heading byte
	gfx     uint16
	weapon  byte
	haste   byte
	brave   byte
	level   byte
	hp, mp  int32
	maxHP   int32
	maxMP   int32

	actors map[int32]actor
	bag    []bagItem
	load   byte     // 負重，滿載是 242
	spells [28]byte // 學會的魔法：每個位元組一級，每個位元一個魔法
	mode   mode

	store       merchant // 正要去的商店，shop 是 nil 代表沒有要買東西
	storeBy     time.Time
	nextShop    time.Time
	dealsLeft   int
	tried       map[int32]time.Time // 試穿過的道具，這個時間之前不再試
	lessons     map[int32]time.Time // 買過的魔法，這個時間之前不再買
	buffed      map[cast]time.Time  // 輔助魔法什麼時候要補
	nextEnchant time.Time
	nextGrowth  time.Time

	ownerHP    int32 // 主人的血量百分比；不知道時是 100
	lostAt     point // 主人消失前要去的那一格
	chasing    bool  // 正在走去 lostAt
	target     int32 // 正在打的怪物
	targetBy   time.Time
	assisting  bool                // 目標是主人或怪物自己找上門的，不看等級
	skip       map[int32]time.Time // 打不到或打不死的怪物，這個時間之前不再找牠
	activity   activity
	activeTill time.Time
	goal       point
	trading    bool
	tradeUntil time.Time // 這個時間之前收到的裝備是主人給的
	confirmAt  time.Time
	restartAt  time.Time
	nextArm    time.Time
	nextPotion time.Time
	nextSpell  time.Time
	nextAttack time.Time
	nextTalk   time.Time
	greeted    time.Time
}

func newCompanion(tc *TestClient, c *crew, class int) *companion {
	return &companion{
		TestClient: tc, crew: c, class: class, ownerHP: 100,
		actors: map[int32]actor{}, skip: map[int32]time.Time{},
		tried: map[int32]time.Time{}, lessons: map[int32]time.Time{}, buffed: map[cast]time.Time{},
	}
}

// later 排定一段時間後送出的封包。
func (b *companion) later(after time.Duration, pkt *packet.Writer) {
	b.tasksMu.Lock()
	defer b.tasksMu.Unlock()
	b.tasks = append(b.tasks, task{time.Now().Add(after), pkt})
}

// dueTask 取出一件時間到了的事。
func (b *companion) dueTask(now time.Time) *packet.Writer {
	b.tasksMu.Lock()
	defer b.tasksMu.Unlock()
	i := slices.IndexFunc(b.tasks, func(t task) bool { return !now.Before(t.at) })
	if i < 0 {
		return nil
	}
	pkt := b.tasks[i].pkt
	b.tasks = slices.Delete(b.tasks, i, i+1)
	return pkt
}

const (
	actionDie      = 8
	teleportUnlock = 7
	eventWeight    = 10
	statusBusy     = 2 * time.Second // 交易完成後多久內收到的東西仍算主人給的
)

// observe 依收到的封包更新狀況。
func (b *companion) observe(raw []byte) {
	r := packet.NewReader(raw)
	b.mu.Lock()
	defer b.mu.Unlock()
	switch raw[0] {
	case packet.S_OPCODE_WORLD:
		b.mapID = int16(r.ReadH())
		clear(b.actors)
		b.target, b.chasing, b.held, b.activeTill = 0, false, false, time.Time{}
		b.store = merchant{}
	case packet.S_OPCODE_PUT_OBJECT:
		b.seeObject(r)
	case packet.S_OPCODE_MOVE_OBJECT: // 座標是移動前的位置
		id := r.ReadD()
		from := point{int32(r.ReadH()), int32(r.ReadH())}
		heading := r.ReadC()
		if a, ok := b.actors[id]; ok && heading < 8 {
			a.at, a.heading = from.step(heading), heading
			b.actors[id] = a
		}
	case packet.S_OPCODE_CHANGEHEADING:
		id, heading := r.ReadD(), r.ReadC()
		if a, ok := b.actors[id]; ok && heading < 8 {
			a.heading = heading
			b.actors[id] = a
		}
	case packet.S_OPCODE_REMOVE_OBJECT:
		b.loseObject(r.ReadD())
	case packet.S_OPCODE_ACTION:
		if id, action := r.ReadD(), r.ReadC(); action == actionDie && b.actors[id].monster {
			delete(b.actors, id)
		}
	case packet.S_OPCODE_ATTACK:
		_ = r.ReadC() // 動作
		b.seeAttack(r.ReadD(), r.ReadD())
	case packet.S_OPCODE_CHANGE_DESC:
		if id, weapon := r.ReadD(), r.ReadC(); id == b.id {
			b.weapon = weapon
		}
	case packet.S_OPCODE_PARALYSIS: // 偶數是施加、奇數是解除；7 是解除傳送鎖定
		if kind := r.ReadC(); kind != teleportUnlock {
			b.held = kind%2 == 0
		}
	case packet.S_OPCODE_SPEED:
		if id, haste := r.ReadD(), r.ReadC(); id == b.id {
			b.haste = haste
		}
	case packet.S_OPCODE_HIT_POINT:
		b.hp, b.maxHP = r.ReadD(), r.ReadD()
	case packet.S_OPCODE_MANA_POINT:
		b.mp, b.maxMP = r.ReadD(), r.ReadD()
	case packet.S_OPCODE_STATUS:
		b.readStatus(r)
	case packet.S_OPCODE_HP_METER:
		if id, percent := r.ReadD(), int32(r.ReadH()); b.actors[id].name == b.crew.cfg.owner {
			b.ownerHP = min(percent, 100)
		}
	case packet.S_OPCODE_ADD_INVENTORY_BATCH:
		b.bag = readBag(r)
		for i := range b.bag {
			b.bag[i].info = b.crew.book.identify(b.bag[i].name, b.bag[i].gfx)
		}
	case packet.S_OPCODE_ADD_ITEM:
		it := readItem(r)
		it.info = b.crew.book.identify(it.name, it.gfx)
		it.gift = b.trading || time.Now().Before(b.tradeUntil)
		b.bag = append(b.bag, it)
		if equipment(it.use) && it.gift {
			b.tried[it.id] = time.Now().Add(retryEvery)
			b.later(time.Second, useItem(it.id)) // 主人給的裝備直接穿上
		}
	case packet.S_OPCODE_CHANGE_ITEM_USE:
		if i := b.renameItem(r.ReadD(), r.ReadS()); i >= 0 {
			b.bag[i].count = r.ReadD()
		}
	case packet.S_OPCODE_CHANGE_ITEM_DESC:
		b.renameItem(r.ReadD(), r.ReadS())
	case packet.S_OPCODE_ADD_SPELL:
		b.learnSpells(r)
	case packet.S_OPCODE_EVENT:
		if r.ReadC() == eventWeight {
			b.load = r.ReadC()
		}
	case packet.S_OPCODE_REMOVE_INVENTORY:
		id := r.ReadD()
		b.bag = slices.DeleteFunc(b.bag, func(it bagItem) bool { return it.id == id })
	case packet.S_OPCODE_SAY:
		channel, _ := r.ReadC(), r.ReadD()
		b.hear(channel, r.ReadS())
	case packet.S_OPCODE_MESSAGE:
		b.hear(r.ReadC(), r.ReadS())
	case packet.S_OPCODE_TELL:
		b.hearWhisper(r.ReadS(), r.ReadS())
	case packet.S_OPCODE_YES_NO:
		_, _ = r.ReadH(), r.ReadD()
		b.answer(r.ReadH(), r.ReadS())
	case packet.S_OPCODE_TRADE:
		b.trading, b.confirmAt = true, time.Now().Add(statusBusy)
	case packet.S_OPCODE_TRADESTATUS:
		b.trading, b.tradeUntil = false, time.Now().Add(statusBusy)
	}
}

// seeObject 讀取外觀封包。玩家、怪物、NPC 與地上的道具都用同一種格式。
func (b *companion) seeObject(r *packet.Reader) {
	a := actor{at: point{int32(r.ReadH()), int32(r.ReadH())}}
	id := r.ReadD()
	gfx, status := r.ReadH(), r.ReadC()
	a.heading = r.ReadC() % 8
	_ = r.ReadC() // 亮度
	haste := r.ReadC()
	exp := r.ReadD()
	_ = r.ReadH() // 正義值
	a.name = r.ReadS()
	_ = r.ReadS() // 稱號
	flags := r.ReadC()
	_ = r.ReadD()
	_ = r.ReadS() // 血盟
	master := r.ReadS()
	_, _, _ = r.ReadC(), r.ReadC(), r.ReadC()
	a.level = r.ReadC()

	switch {
	case id < firstNpcID && a.name == b.charName:
		b.id, b.at, b.heading, b.gfx, b.weapon, b.haste = id, a.at, a.heading, gfx, status, haste
		b.brave = flags >> 4
		b.entered = true
	case id < firstNpcID:
		a.player = true
		b.actors[id] = a
		if a.name == b.crew.cfg.owner {
			b.chasing = false
			b.greet()
		}
	case id < firstDoorID && status != actionDie:
		// 商人、警衛的經驗值是 0；寵物、召喚獸與隨從的主人欄位有名字
		a.monster = exp > 0 && master == ""
		b.actors[id] = a
	}
}

// firstDoorID 以上是門、地面魔法與地上的道具。
const firstDoorID = 300_000_000

func (b *companion) loseObject(id int32) {
	if a := b.actors[id]; a.player && a.name == b.crew.cfg.owner && b.mode == modeFollow {
		// 主人走遠或進了傳送點：往他最後的方向多走一步，才會踩到同一個傳送點
		b.chasing, b.lostAt = true, a.at.step(a.heading)
	}
	delete(b.actors, id)
}

// seeAttack 決定要不要加入戰鬥：主人打的怪、打主人或打自己的怪。
func (b *companion) seeAttack(attacker, victim int32) {
	enemy := victim
	switch {
	case attacker == b.id:
		return
	case b.actors[attacker].name == b.crew.cfg.owner:
		if b.mode != modeFollow {
			return
		}
	case victim == b.id, b.mode == modeFollow && b.actors[victim].name == b.crew.cfg.owner:
		enemy = attacker
	default:
		return
	}
	if b.actors[enemy].monster && (b.target == 0 || !b.assisting) {
		b.engage(enemy, true)
	}
}

func (b *companion) engage(id int32, assisting bool) {
	b.target, b.assisting, b.targetBy = id, assisting, time.Now().Add(40*time.Second)
}

func (b *companion) readStatus(r *packet.Reader) {
	_ = r.ReadD() // 角色編號
	level := r.ReadC()
	_ = r.ReadD() // 經驗值
	for range 6 {
		_ = r.ReadC()
	}
	b.hp, b.maxHP, b.mp, b.maxMP = r.ReadD(), r.ReadD(), r.ReadD(), r.ReadD()
	if b.level > 0 && level > b.level {
		b.say(time.Second, pick(linesLevelUp))
	}
	b.level = level
}

func readItem(r *packet.Reader) bagItem {
	it := bagItem{id: r.ReadD()}
	_ = r.ReadH()
	it.use = r.ReadC()
	_ = r.ReadC()
	it.gfx = r.ReadH()
	_ = r.ReadC()
	it.count = r.ReadD()
	_ = r.ReadC()
	it.rename(r.ReadS())
	return it
}

// rename 更新顯示名稱；強化等級與有沒有穿著都寫在名稱裡。
func (it *bagItem) rename(name string) {
	it.name = name
	it.enchant, _ = splitEnchant(name)
	it.equipped = strings.Contains(name, "($9)") || strings.Contains(name, "($117)")
}

// renameItem 更新背包裡一件道具的名稱，回傳它的位置，沒有時是 -1。
func (b *companion) renameItem(id int32, name string) int {
	i := slices.IndexFunc(b.bag, func(it bagItem) bool { return it.id == id })
	if i >= 0 {
		b.bag[i].rename(name)
	}
	return i
}

func readBag(r *packet.Reader) []bagItem {
	const tail = 11
	bag := make([]bagItem, r.ReadC())
	for i := range bag {
		bag[i] = readItem(r)
		r.ReadBytes(int(r.ReadC()) + tail)
	}
	return bag
}

// equipment 判斷使用類型是不是武器或防具（data.UseTypeToID 的編號）。
func equipment(use byte) bool {
	switch use {
	case 1, 2, 18, 19, 20, 21, 22, 24, 25, 37, 40, 57:
		return true
	}
	return false
}

// owner 回傳畫面內的主人；呼叫端要持有 mu。
func (b *companion) owner() (actor, bool) {
	for _, a := range b.actors {
		if a.player && a.name == b.crew.cfg.owner {
			return a, true
		}
	}
	return actor{}, false
}
