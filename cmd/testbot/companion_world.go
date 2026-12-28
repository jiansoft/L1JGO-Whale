package main

import (
	"cmp"
	"fmt"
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
	at       point
	heading  byte
	name     string
	level    byte
	gfx      uint16
	clan     string
	player   bool
	monster  bool
	dead     bool              // 玩家倒在地上
	hp       int32             // 血量百分比
	foe      *data.NpcTemplate // 怪物的資料，認不出來時是 nil
	dummy    bool              // 木人
	poisoned bool              // 中毒
	hidden   bool              // 怪物躲起來了，打不到
	buried   bool              // 躲在地下，無所遁形術叫得出來

	foughtBy int32 // 最後打牠的玩家
	foughtAt time.Time
	struck   int32     // 看著牠受了多少傷害
	roused   time.Time // 怪物最近一次打人或被打
}

// bagItem 是背包裡的一件道具。
type bagItem struct {
	id       int32
	name     string
	gfx      uint16 // 背包圖示
	use      byte
	bless    byte // 0 祝福、1 普通、2 詛咒、3 還沒鑑定；封印的再加 128
	count    int32
	enchant  int
	heals    int32 // 喝下去大約補多少血，見 potionPower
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
	schooling
	clanlife
	steward
	teller
	dealer
	wardrobe
	siegework
	totemist
	mentor    bool                 // 帶別人練功的人，包括護衛
	veteran   bool                 // 另外的那些很強的人，不管有沒有在帶別人
	warden    bool                 // 護衛：跟著別的隊伍保護他們，不入隊
	ward      string               // 護衛：現在負責的隊伍的隊長
	assaults  map[int32]assault    // 護衛：正在打別人的怪物
	avoid     map[string]time.Time // 護衛：去不了的隊伍，到什麼時候以後再考慮
	weak      []place              // 裝備還不夠好、打不動的基地
	nextGauge time.Time            // 什麼時候再看自己打得動哪裡
	exit      exit                 // 去別張地圖的基地時，選好的那條路
	penance   penance              // 付錢找回倒下時扣掉的經驗，見 companion_reclaim.go
	stayed    time.Time            // 上次說自己在大洞穴等盟友叫是什麼時候，見 companion_hail.go
	nextHail  time.Time            // 王族：什麼時候再看有沒有盟友等著被叫
	guided    bool                 // 現在的隊長是帶隊的人
	nextFetch time.Time            // 什麼時候再看有沒有人在村裡等
	fetched   time.Time            // 上次回村接人的時間

	stillAt    point     // 站著不動的位置
	stillSince time.Time // 從什麼時候開始沒有動
	hemmed     bool      // 被旁邊的人圍住，走不出去
	nextHem    time.Time // 什麼時候再檢查一次
	asideTill  time.Time // 讓路給別人，這之前不要走回去
	nextAside  time.Time // 什麼時候再看有沒有擋到人

	tasksMu sync.Mutex // 只保護 tasks；其他機器人也會排進來，拿著它時不可以再拿 mu
	tasks   []task

	mu        sync.Mutex
	entered   bool
	title     string // 現在的稱號
	honor     string // 想要的稱號
	nextHonor time.Time
	held      bool // 麻痺、暈眩或被固定，送出移動也沒用
	poisoned  bool
	id        int32
	mapID     int16
	at        point
	heading   byte
	gfx       uint16
	weapon    byte
	haste     byte
	brave     byte
	level     byte
	exp       int64
	hp, mp    int32
	maxHP     int32
	maxMP     int32
	str       int
	dex       int
	intel     int
	wis       int
	con       int
	sp        int // 魔法攻擊
	mr        int // 抗魔
	ac        int

	foes       map[int32]foe         // 正在打自己或主人的怪物
	rates      map[strikeKey]float64 // 公式算出的每次平均傷害
	spellRates map[spellKey]float64  // 公式算出的魔法平均傷害
	dealt      map[strikeKey]tally   // 實際打出的傷害
	taken      map[int32]tally       // 怪物編號 → 實際受到的傷害
	blows      map[blowKey]float64   // 公式算出的怪物每次平均傷害
	ownerHits  tally                 // 主人實際打出的傷害
	fears      map[int32]fear        // 怪物編號 → 剛被牠打倒過
	raiding    bool                  // 正在找隊友合力打 target
	markAt     point                 // 用來判斷有沒有卡住
	marked     time.Time
	strode     time.Time      // 上次往前走的時間
	wayOut     []byte         // 陷在牆裡時，還要往哪些方向走才出得來
	wayAt      place          // 走到這裡了
	rations    map[int]ration // 每組限時地圖今天還剩多久
	clocked    bool           // 進了這張地圖以後，已經收過剩餘時間
	healBy     time.Time      // 倒下後在村裡養血，最多養到什麼時候
	luring     int32          // 正在等哪一隻躲起來的怪物出來
	lureBy     time.Time
	nextReveal time.Time
	nextHome   time.Time
	nextWarn   time.Time
	fleeUntil  time.Time
	nextFlee   time.Time
	gashes     []gash // 最近幾次掉的血
	ran        lap    // 離開大洞穴時跑到哪裡了
	nextVanish time.Time
	trapped    bool      // 在走不出去的地方，只能用卷軸離開
	restUntil  time.Time // 坐下休息到什麼時候，零值代表沒有在休息
	nextRest   time.Time
	nextBoost  time.Time
	nocked     int32   // 選了哪一種箭
	trip       journey // 正要去的地方
	jumped     bool    // 剛被傳送到別的地方
	nextTrip   time.Time
	nextPeek   time.Time // 什麼時候再看看遠處有沒有好很多的練功點
	nextChart  time.Time // 什麼時候可以再放大範圍找路
	path       path
	noWay      map[place]time.Time // 走不到的地方，這個時間之前不再試
	nextCount  time.Time           // 什麼時候再數一次附近的怪物
	wants      map[int32]bool      // 主人交代要打的怪物

	expFrom   int64 // 上線時的經驗值，用來估計練功速度
	expSince  time.Time
	kills     int       // 上線後打倒幾隻
	killedAt  time.Time // 最近一次打倒怪物
	loot      []string  // 打到的裝備與道具
	news      []string  // 剛發生、還沒說過的事
	lastDeath string    // 上次怎麼倒下的
	fledWhy   string    // 上次為什麼逃跑
	fledAt    time.Time

	wantsBy   time.Time // 主人指定的怪物打到什麼時候
	peaceTill time.Time // 這個時間之前主人不要大家動手
	yieldTill time.Time // 這個時間之前不碰主人正在打的怪物
	cureTill  time.Time // 這個時間之前要去替主人解毒
	nextCure  time.Time
	healOwner time.Time            // 這個時間之前要補主人，不管他剩多少血
	reviveBy  time.Time            // 這個時間之前要去復活主人
	clearTill time.Time            // 這個時間之前在主人附近找怪打
	supplyBy  time.Time            // 這個時間之前要去補給，不管離主人多遠
	pickTill  time.Time            // 這個時間之前撿地上的東西
	errand    errand               // 主人要的東西
	queue     []request            // 主人一起交代、還沒輪到的事
	queueBy   time.Time            // 到時候還沒輪到就算了
	hurryTill time.Time            // 主人叫人過來，這個時間之前先不管怪物
	holdTill  time.Time            // 帶路時主人要大家等一下
	partyAt   time.Time            // 最近一次收到隊伍通報
	recruitBy time.Time            // 這個時間之前要把主人與隊友邀進隊伍
	invited   map[int32]invitation // 角色編號 → 邀請過他幾次
	hearing   string               // 正在處理主人的哪一句話
	local     bool                 // 正在做的事只有主人身邊的人能做
	leading   bool                 // 正在帶路
	stayThere bool                 // 到了之後在那裡等
	awaiting  bool                 // 在約好的地方等主人，看到他就跟上
	loose     bool                 // 主人要大家站開一點
	willing   bool                 // 自己跟上主人的，不是他叫的
	offDuty   bool                 // 主人停很久，先在附近練功
	dreaded   map[dread]bool       // 會主動攻擊又打不贏的怪物
	waitSince time.Time            // 帶路時從什麼時候開始等主人
	told      place                // 帶路時已經說明過的傳送點
	toldAt    time.Time
	heardOn   byte               // 主人剛剛在哪個頻道說話
	serving   bool               // 正在回答主人，可以順便提議幫忙
	stock     map[int32]int32    // 給隊友看的背包內容
	litter    map[int32]leftover // 地上的道具

	actors   map[int32]actor
	ownerObj int32     // 主人最近一次出現時的編號
	nextLook time.Time // 什麼時候再看主人是不是不見了
	bag      []bagItem
	load     byte  // 負重，滿載是 242
	food     int32 // 飽食度，見 foodFull；伺服器還沒說之前當作吃飽了
	nextBite time.Time
	meal     meal
	spells   spellbook
	mode     mode

	store        merchant // 正要去的商店，shop 是 nil 代表沒有要買東西
	nextShop     time.Time
	nextGift     time.Time // 什麼時候可以再找旅人諮詢員領裝備
	nextBag      time.Time // 什麼時候可以再找他買魔法袋
	nextUnpack   time.Time
	nextOpen     time.Time // 什麼時候可以再試著打開魔法袋
	stops        []place   // 找主人時，這個村莊還沒去看的地方
	nextFarShop  time.Time // 什麼時候可以再為了裝備跑遠
	nextHaul     time.Time // 什麼時候可以再為了賣一整疊用不到的東西跑遠
	nextQuest    time.Time // 什麼時候可以再專程去買想要的裝備
	nextOffers   time.Time
	offered      []ware // 去得了的店賣的東西
	dealsLeft    int
	bids         []bid                 // 這一趟開口買過的東西
	tried        map[int32]time.Time   // 試穿過的道具，這個時間之前不再試
	lessons      map[int32]time.Time   // 買過的魔法，這個時間之前不再買
	buffed       map[cast]time.Time    // 輔助魔法什麼時候要補
	blessings    map[blessed]time.Time // 替隊友放的魔法什麼時候要補
	pledge       int32                 // 留給隊友加持的魔力，不拿去打怪
	nextEnchant  time.Time
	nextDiscard  time.Time
	lastPrize    float64 // 最近挑的怪物有多划算，每秒幾點經驗
	promise      float64 // 現在這個練功的地方，照估計每秒有多少好處
	harvestExp   int64   // 上次記錄練功效率時的經驗與時間
	harvestAt    time.Time
	kiteHP       int32 // 上次記錄邊退邊打時的血量與時間
	kiteAt       time.Time
	nextTonic    time.Time // 什麼時候可以再為了加速去找新手導師
	rallyBy      time.Time // 隊長：在村裡集合到什麼時候
	delving      bool      // 正和隊伍去地下練功，見 companion_delve.go
	arrived      bool      // 隊長：這一趟已經走到了
	lone         bool      // 這一陣子自己練功，見 companion_lone.go
	loneExp      int64     // 上次看的時候有多少經驗
	loneAt       time.Time // 自己練功時，上次有經驗是什麼時候
	sociable     time.Time // 到什麼時候都編隊：自己練太久沒有經驗
	coping       bool      // 一個人在 copedIn 打不打得動
	copedIn      place
	nextCope     time.Time // 什麼時候重算
	crossedAt    time.Time // 出征時上次全隊都在一起、過傳送點或出發的時間
	passed       place     // 出征時上次想事情的位置，用來看出剛被傳送
	ralliedAt    time.Time // 隊長：什麼時候到村裡的
	nextRally    time.Time
	noReturn     time.Time // 隊長：回不了村裡，到什麼時候才再找路
	grounded     time.Time // 在這之前不搬家：沒有傳送可以搭，只能走很遠的路
	huddleBy     time.Time // 隊長：整隊休息到什麼時候
	nextHuddle   time.Time
	nextAlms     time.Time
	nextBail     time.Time      // 什麼時候可以再用卷軸保命
	nextScavenge time.Time      // 什麼時候再看地上有沒有要撿的
	nextRenounce time.Time      // 什麼時候再看有沒有不准拿的武器
	jinxed       bool           // 剛才想換裝備時，伺服器說穿著的受了詛咒
	nextUncurse  time.Time      // 什麼時候可以再用解除詛咒的卷軸
	cleansed     map[int32]bool // 用過解除詛咒的卷軸時，身上穿著哪些
	fetching     int32          // 正要去撿哪一樣
	grabbed      int32          // 剛說要撿起來的東西
	grabbedAt    time.Time
	nextKin      time.Time           // 什麼時候再看盟友要不要自己用不到的裝備
	kinBy        time.Time           // 追不上要給的盟友時，什麼時候放棄
	nextChip     time.Time           // 什麼時候可以再拿錢去湊魔法袋
	crowd        float64             // 旁邊的隊員合計的戰力，以自己為 1
	frail        int32               // 隊伍裡血最少的人滿血是多少；沒有隊伍時是 0
	softest      int                 // 隊伍裡最低的魔防
	blasts       map[hurtKey]float64 // 怪物編號 → 放一次範圍魔法的傷害
	jolts        map[hurtKey]float64 // 每種怪物最痛的一次魔法
	captain      string              // 一起練功的隊長，自己是隊長或沒有編隊時是空的
	camp         int                 // 自己這一隊的基地（camps 的位置）
	weaned       bool                // 新手區太擠，還不到 13 級就離開了
	nextEnlist   time.Time           // 什麼時候再確認隊長、去找隊長、邀隊員
	nextMarch    time.Time
	ownPrey      int32 // 自己挑來打的怪物，不是隊長選的
	called       int32 // 叫大家一起來打的怪物
	nextForage   time.Time
	nextMuster   time.Time
	waitTill     time.Time // 隊長等落後的隊員等到什麼時候
	waiting      bool      // 正停下來等
	prizedAt     time.Time
	kept         map[int32]time.Time // 丟過的道具，這個時間之前不再丟
	deaths       int                 // 上線後倒下幾次
	nextGrowth   time.Time

	ownerHP    int32     // 主人的血量百分比；不知道時是 100
	lostAt     point     // 主人消失前要去的那一格
	catching   bool      // 正在走去主人身邊
	chasing    bool      // 正在走去 lostAt
	lostSince  time.Time // 什麼時候開始看不到主人
	ownerLeft  time.Time // 主人最近一次離開畫面
	target     int32     // 正在打的怪物
	chaseBy    time.Time // 到這時候還碰不到目標就放棄
	targetBy   time.Time
	assisting  bool                // 目標是主人或怪物自己找上門的，不看等級
	skip       map[int32]time.Time // 打不到或打不死的怪物，這個時間之前不再找牠
	distant    map[int32]time.Time // 要繞太遠才碰得到的怪物，這個時間之前不去找牠；牠自己打過來時照樣還手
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
		TestClient: tc, crew: c, class: class, ownerHP: 100, food: foodFull,
		actors: map[int32]actor{}, litter: map[int32]leftover{}, skip: map[int32]time.Time{}, distant: map[int32]time.Time{},
		tried: map[int32]time.Time{}, cleansed: map[int32]bool{}, lessons: map[int32]time.Time{}, buffed: map[cast]time.Time{},
		noWay: map[place]time.Time{}, kept: map[int32]time.Time{},
		dreaded: map[dread]bool{}, foes: map[int32]foe{}, rates: map[strikeKey]float64{}, spellRates: map[spellKey]float64{}, dealt: map[strikeKey]tally{}, taken: map[int32]tally{}, blows: map[blowKey]float64{}, fears: map[int32]fear{}, str: 10, dex: 10, ac: 10,
		nextTrip:    time.Now().Add(20 * time.Second), // 剛上線先看看附近
		nextFarShop: time.Now().Add(farShopEvery / 3),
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
		b.mapID, b.clocked = int16(r.ReadH()), false
		b.delved = b.delved || b.auditing() && b.mapID == keepStaffs[b.keep].dungeon
		clear(b.actors)
		clear(b.litter)
		b.target, b.chasing, b.held, b.activeTill = 0, false, false, time.Time{}
		b.jumped, b.path, b.entered = true, path{}, false // 等收到自己的新位置再行動
		b.fleeUntil, b.restUntil = time.Time{}, time.Time{}
		clear(b.foes)
		clear(b.skip)
		clear(b.distant)
	case packet.S_OPCODE_PUT_OBJECT:
		b.seeObject(r)
	case packet.S_OPCODE_MOVE_OBJECT: // 座標是移動前的位置
		id := r.ReadD()
		from := point{int32(r.ReadH()), int32(r.ReadH())}
		heading := r.ReadC()
		if a, ok := b.actors[id]; ok && heading < 8 {
			a.at, a.heading, a.dead = from.step(heading), heading, false
			b.actors[id] = a
			if b.sight(a) {
				b.crew.stir(time.Now())
			}
		}
	case packet.S_OPCODE_CHANGEHEADING:
		id, heading := r.ReadD(), r.ReadC()
		if a, ok := b.actors[id]; ok && heading < 8 {
			a.heading = heading
			b.actors[id] = a
		}
	case packet.S_OPCODE_CHARTITLE:
		if r.ReadD() == b.id {
			b.title = r.ReadS()
		}
	case packet.S_OPCODE_REMOVE_OBJECT:
		b.loseObject(r.ReadD())
	case packet.S_OPCODE_ACTION:
		if id, action := r.ReadD(), r.ReadC(); action == actionDie {
			b.seeDeath(id)
		} else if id >= firstDoorID {
			b.doorMoved(id, action)
		}
	case packet.S_OPCODE_CASTLEMASTER:
		b.onCrown(int32(r.ReadC()), r.ReadD(), time.Now())
	case packet.S_OPCODE_WAR:
		b.onDeclare(r.ReadC(), r.ReadS(), r.ReadS())
	case packet.S_OPCODE_ATTACK:
		action, attacker, victim := r.ReadC(), r.ReadD(), r.ReadD()
		b.learnHit(action, attacker, victim, int32(r.ReadH()))
		b.seeAttack(attacker, victim)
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
	case packet.S_OPCODE_SKILLBRAVE:
		if id, brave := r.ReadD(), r.ReadC(); id == b.id {
			b.brave = brave
		}
	case packet.S_OPCODE_HIT_POINT:
		hp, maxHP := r.ReadD(), r.ReadD()
		b.feel(hp, maxHP, time.Now())
	case packet.S_OPCODE_MANA_POINT:
		b.mp, b.maxMP = r.ReadD(), r.ReadD()
	case packet.S_OPCODE_STATUS:
		b.readStatus(r)
	case packet.S_OPCODE_MAGIC_STATUS:
		b.sp, b.mr = int(r.ReadC()), int(r.ReadH())
	case packet.S_OPCODE_HP_METER:
		id, percent := r.ReadD(), min(int32(r.ReadH()), 100)
		if a, ok := b.actors[id]; ok {
			a.hp = percent
			b.actors[id] = a
			if a.name == b.crew.cfg.owner {
				b.ownerHP = percent
			}
		}
	case packet.S_OPCODE_ADD_INVENTORY_BATCH:
		b.bag = readBag(r)
		for i := range b.bag {
			b.bag[i].recognize(b.crew.book)
		}
	case packet.S_OPCODE_ADD_ITEM:
		it := readItem(r)
		it.recognize(b.crew.book)
		it.gift = b.trading || time.Now().Before(b.tradeUntil)
		b.bag = append(b.bag, it)
		b.noteLoot(it)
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
	case packet.S_OPCODE_ITEMCOLOR:
		b.recolor(r.ReadD(), r.ReadC())
	case packet.S_OPCODE_ADD_SPELL:
		b.learnSpells(r)
	case packet.S_OPCODE_EXP:
		_ = r.ReadC()
		b.gainExp(int64(r.ReadD()))
	case packet.S_OPCODE_EVENT:
		if kind := r.ReadC(); kind == eventWeight {
			b.load = r.ReadC()
		} else if kind == eventFood {
			b.food = int32(r.ReadC())
		} else if kind == eventMapTimer {
			b.onMapTimer(time.Duration(r.ReadH())*time.Second, time.Now())
		} else if kind == eventRank {
			b.onRank(int16(r.ReadC()), r.ReadS())
		} else if kind <= eventWarTaken {
			b.onWar(kind, int32(r.ReadC()), time.Now())
		} else {
			b.readParty(kind, r)
		}
	case packet.S_OPCODE_REMOVE_INVENTORY:
		id := r.ReadD()
		b.bag = slices.DeleteFunc(b.bag, func(it bagItem) bool { return it.id == id })
	case packet.S_OPCODE_SAY:
		channel, _ := r.ReadC(), r.ReadD()
		b.hear(channel, r.ReadS())
	case packet.S_OPCODE_MESSAGE:
		b.hear(r.ReadC(), r.ReadS())
	case packet.S_OPCODE_MESSAGE_CODE:
		code, args := r.ReadH(), make([]string, r.ReadC())
		for i := range args {
			args[i] = r.ReadS()
		}
		b.onCastleNotice(code, args)
		b.hearNotice(code, strings.Join(args[:min(len(args), 1)], ""))
	case packet.S_OPCODE_HYPERTEXT:
		if npc := r.ReadD(); npc != b.id {
			page, _ := r.ReadS(), r.ReadH()
			words := make([]string, min(r.ReadH(), 64))
			for i := range words {
				words[i] = r.ReadS()
			}
			b.onPage(npc, page, words)
		}
	case packet.S_OPCODE_RETRIEVE_LIST:
		b.onVault(r)
	case packet.S_OPCODE_INPUTAMOUNT:
		b.onHowMany(r)
	case packet.S_OPCODE_TAXRATE, packet.S_OPCODE_DRAWAL, packet.S_OPCODE_DEPOSIT:
		b.onCastleWindow(raw[0], r)
	case packet.S_OPCODE_POISON: // 後面兩個位元組是綠色與灰色
		id, green, gray := r.ReadD(), r.ReadC(), r.ReadC()
		b.poison(id, green+gray != 0)
	case packet.S_OPCODE_RESURRECTION:
		if a, ok := b.actors[r.ReadD()]; ok && a.name == b.crew.cfg.owner {
			b.owned(func(a *actor) { a.dead = false })
		}
	case packet.S_OPCODE_TELL:
		b.hearWhisper(r.ReadS(), r.ReadS())
	case packet.S_OPCODE_CLANNAME:
		id, clan := r.ReadD(), r.ReadS()
		_, _ = r.ReadD(), r.ReadC()
		const joined = 0x0a
		if id == b.id && r.ReadC() == joined {
			b.joinClan(clan)
		} else if id == b.id {
			b.joinClan("")
		}
	case packet.S_OPCODE_YES_NO:
		_, _ = r.ReadH(), r.ReadD()
		b.answer(r.ReadH(), r.ReadS())
	case packet.S_OPCODE_TRADE:
		b.trading, b.partner, b.confirmAt = true, r.ReadS(), time.Now().Add(statusBusy)
	case packet.S_OPCODE_TRADESTATUS:
		b.closeTrade(r.ReadC() == 0)
	}
	switch raw[0] {
	case packet.S_OPCODE_ADD_INVENTORY_BATCH, packet.S_OPCODE_ADD_ITEM, packet.S_OPCODE_CHANGE_ITEM_USE, packet.S_OPCODE_REMOVE_INVENTORY:
		b.takeStock()
	}
}

// takeStock 更新給隊友看的背包內容；每次都換一份新的，隊友才不會讀到改到一半的。
func (b *companion) takeStock() {
	stock := make(map[int32]int32, len(b.bag))
	for _, it := range b.bag {
		if it.info != nil && !it.equipped {
			stock[it.kind()] += max(it.count, 1)
		}
	}
	b.stock = stock
}

// seeDeath 處理畫面上有人倒下：記下自己的戰績，主人倒下時想辦法救他。
func (b *companion) seeDeath(id int32) {
	a := b.actors[id]
	now := time.Now()
	if a.monster {
		if a.foughtBy == b.id {
			b.kills++
			b.killedAt = now
		}
		delete(b.actors, id)
		return
	}
	if !a.player {
		return
	}
	a.dead = true
	b.actors[id] = a
	if a.name != b.crew.cfg.owner {
		return
	}
	if b.find(reviveScrollID) != 0 && b.crew.claim("revive", 1, now) {
		b.reviveBy = now.Add(20 * time.Second)
		b.say(time.Second, pick([]string{"撐住 我拉你", "等我 我有復活卷軸"}))
	} else if b.crew.claim("mourn", 1, now) {
		b.say(2*time.Second, pick([]string{"你倒了! 我去找你", "啊 你掛了 回村等我"}))
	}
}

// gainExp 更新經驗值，並記下剛上線時有多少，用來估計練功的速度。
func (b *companion) gainExp(exp int64) {
	if b.expSince.IsZero() {
		b.expFrom, b.expSince = exp, time.Now()
	}
	if exp > b.exp {
		b.confirmShot(time.Now())
		b.earnedAt = time.Now()
		if time.Since(b.penance.paidAt) < reclaimSoon { // 付錢找回來的不算練功的速度
			b.expFrom += exp - b.exp
		}
	}
	b.exp = exp
}

// noteLoot 記下打怪掉的裝備與稀有道具；買來的與主人給的不算。
func (b *companion) noteLoot(it bagItem) {
	const worthTelling = 500
	if it.info == nil || it.gift || b.store.shop != nil || time.Since(b.killedAt) > 3*time.Second {
		return
	}
	if it.info.Category == data.CategoryEtcItem && b.crew.book.price[it.info.ItemID] < worthTelling {
		return
	}
	b.loot = append(b.loot, it.info.Name)
	if !b.share(it, time.Now()) {
		b.recall("打到" + it.info.Name + " 運氣不錯")
	}
}

// seeObject 讀取外觀封包。玩家、怪物、NPC 與地上的道具都用同一種格式。
func (b *companion) seeObject(r *packet.Reader) {
	a := actor{at: point{int32(r.ReadH()), int32(r.ReadH())}, hp: 100}
	id := r.ReadD()
	gfx, status := r.ReadH(), r.ReadC()
	a.heading = r.ReadC() % 8
	_ = r.ReadC() // 亮度
	haste := r.ReadC()
	exp := r.ReadD()
	_ = r.ReadH() // 正義值
	a.name = r.ReadS()
	title := r.ReadS()
	flags := r.ReadC()
	_ = r.ReadD()
	clan := r.ReadS()
	master := r.ReadS()
	rank := r.ReadC() // 自己的外觀才有
	_, _ = r.ReadC(), r.ReadC()
	a.level, a.gfx, a.clan = r.ReadC(), gfx, clan

	switch {
	case id < firstNpcID && a.name == b.charName:
		b.id, b.at, b.heading, b.gfx, b.weapon, b.haste = id, a.at, a.heading, gfx, status, haste
		b.brave = flags >> 4
		b.poisoned = flags&1 != 0
		b.entered, b.title = true, title
		b.joinClan(clan)
		if clan != "" {
			b.standing = int16(rank >> 4)
		}
	case id < firstNpcID:
		a.player, a.dead, a.poisoned = true, status == actionDie, flags&1 != 0
		b.actors[id] = a
		if a.name == b.crew.cfg.owner {
			b.ownerObj = id
		}
		if b.sight(a) {
			b.crew.recognize(gfx)
			b.welcome()
		}
	case id < firstDoorID && status != actionDie:
		// 商人、警衛的經驗值是 0，寵物、召喚獸與隨從的主人欄位有名字；奇岩盜賊之類的怪物也沒有經驗值，卻會主動打人
		foe := cmp.Or(b.crew.book.foe(a.name, gfx, b.mapID, a.level), b.crew.book.mimic(a.level, exp))
		a.monster = master == "" && (exp > 0 || foe != nil && foe.Agro && foe.Exp == 0)
		if a.monster {
			a.foe = foe
			a.buried = status == statusBuried
			a.hidden = a.buried || rank == flyingHigh // 怪物的這一欄是飛行旗標
		}
		if a.monster && a.foe == nil && b.crew.book != nil && b.crew.book.dummyGfx[gfx] {
			a.monster, a.dummy = false, true
		}
		if old, ok := b.actors[id]; ok {
			a.hp, a.foughtBy, a.foughtAt = old.hp, old.foughtBy, old.foughtAt
		}
		a = b.conceal(id, a, time.Now())
		b.actors[id] = a
	case id >= firstGroundID:
		b.spot(id, leftover{at: a.at, name: a.name, count: int32(exp)})
	case id >= firstDoorID:
		b.seeDoor(id, a.at, status)
	}
}

// owned 更新主人在畫面上的狀態。
func (b *companion) owned(change func(*actor)) {
	for id, a := range b.actors {
		if a.player && a.name == b.crew.cfg.owner {
			change(&a)
			b.actors[id] = a
		}
	}
}

// sight 把主人的位置告訴大家，沒看到主人的機器人才知道去哪裡找；回傳看到的是不是主人。
func (b *companion) sight(a actor) bool {
	if !a.player || a.name != b.crew.cfg.owner {
		return false
	}
	b.crew.sighted(place{b.mapID, a.at}, time.Now())
	return true
}

// welcome 看到主人出現：約好等他的就跟上，留在原地的問要不要一起走。
func (b *companion) welcome() {
	now := time.Now()
	away := now.Sub(b.ownerLeft)
	b.chasing = false
	b.crew.stir(now)
	b.greet()
	switch {
	case b.mode != modeStay || b.ownerLeft.IsZero() && !b.awaiting:
	case b.awaiting:
		b.mode, b.awaiting = modeFollow, false
		if b.crew.claim("met", 1, now) {
			b.say(time.Second, pick([]string{"你來啦 走吧", "等到你了"}))
		}
	case away > 20*time.Second && b.crew.claimFor("back", 1, now, time.Minute):
		b.say(time.Second, b.offer("你回來啦 要走了嗎", request{order: orderFollow}, true, now))
	}
	b.ownerLeft = time.Time{}
}

// stir 記下主人剛剛有動靜。
func (c *crew) stir(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ownerStir = now
}

// still 是主人停了多久沒有動靜。
func (c *crew) still(now time.Time) time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ownerStir.IsZero() { // 還沒見過他
		return 0
	}
	return now.Sub(c.ownerStir)
}

// sighted 記下主人最後出現的地方。
func (c *crew) sighted(at place, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ownerAt, c.ownerSeen, c.toldBy = at, now, time.Time{}
}

// whereabouts 是主人最近出現的地方；太久以前的不算。
func (c *crew) whereabouts(now time.Time) (place, bool) {
	var seenAt, toldAt place
	var seen, toldBy time.Time
	if bd := c.glimpse(); bd != nil {
		seenAt, seen, toldAt, toldBy = bd.ownerAt, bd.ownerSeen, bd.toldAt, bd.toldBy
	} else {
		c.mu.Lock()
		seenAt, seen, toldAt, toldBy = c.ownerAt, c.ownerSeen, c.toldAt, c.toldBy
		c.mu.Unlock()
	}
	if now.Sub(seen) >= 10*time.Minute && now.Before(toldBy) {
		return toldAt, true // 他說過自己在哪
	}
	return seenAt, now.Sub(seen) < 10*time.Minute
}

// firstDoorID 以上是門、地面魔法與地上的道具。
const firstDoorID = 300_000_000

func (b *companion) loseObject(id int32) {
	if a := b.actors[id]; a.player && a.name == b.crew.cfg.owner {
		b.ownerLeft = time.Now()
		b.crew.stir(b.ownerLeft)
		if b.mode == modeFollow {
			// 主人走遠或進了傳送點：往他最後的方向多走一步，才會踩到同一個傳送點
			b.chasing, b.lostAt = true, a.at.step(a.heading)
		}
	}
	if l, seen := b.litter[id]; seen && id == b.grabbed && l.info != nil && time.Since(b.grabbedAt) < pickTold { // 剛說要撿就不見了，是自己撿到的
		fmt.Printf("◆ %s「%s」撿到%s\n", time.Now().Format(time.TimeOnly), b.charName, l.name)
	}
	delete(b.actors, id)
	delete(b.litter, id)
}

// seeAttack 決定要不要加入戰鬥：主人打的怪、打主人或打自己的怪。
func (b *companion) seeAttack(attacker, victim int32) {
	b.noteFight(attacker, victim)
	enemy := victim
	switch {
	case attacker == b.id:
		return
	case b.actors[attacker].name == b.crew.cfg.owner:
		b.crew.stir(time.Now())
		if !b.escorting() || b.errand.item != 0 || b.yields(time.Now()) {
			return
		}
		b.peaceTill = time.Time{} // 他自己動手了，就是可以打了
	case b.peaceful(time.Now()), victim != b.id && b.yields(time.Now()):
		return
	case victim == b.id, b.escorting() && b.actors[victim].name == b.crew.cfg.owner:
		enemy = attacker
	default:
		return
	}
	if b.actors[enemy].monster && (b.target == 0 || !b.assisting) {
		b.engage(enemy, true)
	}
}

// noteFight 記下誰在打誰。
func (b *companion) noteFight(attacker, victim int32) {
	now := time.Now()
	if a, ok := b.actors[victim]; ok && a.monster && (attacker == b.id || b.actors[attacker].player) {
		a.foughtBy, a.foughtAt = attacker, now
		b.actors[victim] = a
	}
	for _, id := range []int32{attacker, victim} {
		if a, ok := b.actors[id]; ok && a.monster {
			a.roused = now
			b.actors[id] = a
		}
	}
	mine := victim == b.id
	if b.actors[attacker].monster && (mine || b.actors[victim].name == b.crew.cfg.owner) {
		b.foes[attacker] = foe{now, mine}
	}
	if b.warden && !mine && b.actors[attacker].monster && b.actors[victim].player {
		if b.assaults == nil {
			b.assaults = map[int32]assault{}
		}
		b.assaults[attacker] = assault{b.actors[victim].name, now}
	}
}

func (b *companion) engage(id int32, assisting bool) {
	b.target, b.assisting, b.raiding, b.targetBy = id, assisting, false, time.Now().Add(targetFor)
	b.chaseBy = time.Now().Add(chaseFor)
}

func (b *companion) readStatus(r *packet.Reader) {
	_ = r.ReadD() // 角色編號
	level := r.ReadC()
	b.gainExp(int64(r.ReadD()))
	b.str = int(r.ReadC())
	b.intel, b.wis = int(r.ReadC()), int(r.ReadC())
	b.dex = int(r.ReadC())
	b.con = int(r.ReadC())
	_ = r.ReadC() // 魅
	b.hp, b.maxHP, b.mp, b.maxMP = r.ReadD(), r.ReadD(), r.ReadD(), r.ReadD()
	b.ac = int(int8(r.ReadC()))
	_ = r.ReadD() // 遊戲時間
	b.food = int32(r.ReadC())
	b.load = r.ReadC()
	if b.level > 0 && level > b.level {
		b.say(time.Second, fmt.Sprintf(pick(linesLevelUp), level))
	}
	b.level = level
}

func readItem(r *packet.Reader) bagItem {
	it := bagItem{id: r.ReadD()}
	_ = r.ReadH()
	it.use = r.ReadC()
	_ = r.ReadC()
	it.gfx = r.ReadH()
	it.bless = r.ReadC()
	it.count = r.ReadD()
	_ = r.ReadC()
	it.rename(r.ReadS())
	return it
}

// blessedShift 是祝福道具與普通道具的編號差距；兩種的名稱與圖示完全一樣。
const blessedShift = 100_000

// kind 是道具的種類。祝福的用起來一樣或更好，當成同一種；詛咒的不行，強化卷軸用了反而會變差。
func (it bagItem) kind() int32 {
	if it.info == nil {
		return 0
	}
	if id := it.info.ItemID; id > blessedShift && id < 2*blessedShift && it.info.Bless == 0 {
		return id - blessedShift
	}
	return it.info.ItemID
}

// rename 更新顯示名稱；強化等級與有沒有穿著都寫在名稱裡。
func (it *bagItem) rename(name string) {
	it.name, it.heals = name, potionPower(name)
	it.enchant = enchantOf(name, it.info)
	it.equipped = strings.Contains(name, "($9)") || strings.Contains(name, "($117)")
}

// recognize 認出這是哪一種道具。
func (it *bagItem) recognize(book *handbook) {
	it.info = book.identify(it.name, it.gfx, it.bless)
	it.enchant = enchantOf(it.name, it.info)
}

// renameItem 更新背包裡一件道具的名稱，回傳它的位置，沒有時是 -1。
func (b *companion) renameItem(id int32, name string) int {
	i := slices.IndexFunc(b.bag, func(it bagItem) bool { return it.id == id })
	if i >= 0 {
		b.bag[i].rename(name)
		if b.bag[i].equipped {
			delete(b.tried, id) // 穿上了，換下來之後還可以再穿
		}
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

const manyActors = 40 // 身邊超過這麼多東西算很多

// owner 回傳畫面內的主人；呼叫端要持有 mu。
func (b *companion) owner() (actor, bool) {
	_, a, ok := b.ownerSight()
	return a, ok
}

// ownerSight 是畫面內的主人和他的編號。
func (b *companion) ownerSight() (int32, actor, bool) {
	if len(b.actors) > manyActors { // 人很多時不要每次都一個一個找
		a, ok := b.actors[b.ownerObj]
		return b.ownerObj, a, ok && a.name == b.crew.cfg.owner
	}
	for id, a := range b.actors {
		if a.player && a.name == b.crew.cfg.owner {
			return id, a, true
		}
	}
	return 0, actor{}, false
}
