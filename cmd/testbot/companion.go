package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/l1jgo/server/internal/charcalc"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 陪玩模式 — 機器人像玩家一樣在伺服器裡活動，聽主人的話
// ============================================================

const (
	maxCompanions = 5740 // 有幾盟同時太多人申請而超收 9 人，多帶 9 個才收得滿每一盟
	royalCrew     = 1000 // 前面這麼多個每七個有一個王族；再多的都是盟員，先把血盟收滿
	royalAgain    = 3718 // 前面的血盟到這裡剛好收滿，再多的每一盟的人有一個王族
	royalEnd      = 4706 // 再多的全是盟員，收進退團自創血盟的王族那裡
	// sameIP 是伺服器預設的同一 IP 連線上限。全部用掉時，同一台電腦的玩家自己會連不進去。
	sameIP    = 20
	roomyTeam = 15 // 超過這麼多個就提醒連線數不夠用

	passwordEnv = "TESTBOT_PASSWORD"

	joinEvery = 2 * time.Second // 每個機器人上線的間隔，可以用 -join 改

	// settleIn 是剛建立新帳號時，下一個要多等多久才上線，才不會超過下面說的次數限制；可以用 -settle 改。
	settleIn = 8 * time.Second

	// refusedWait 是被拒絕登入時要等多久再試：伺服器限制同一 IP 每分鐘只能登入失敗 10 次，
	// 自動建立帳號也算在內，超過時的回答和密碼錯誤一樣。
	refusedWait = 70 * time.Second
	refusedMost = 3 // 被拒絕幾次才放棄

	reconnectMin = 10 * time.Second
	reconnectMax = 2 * time.Minute
)

// errRefused 代表再試也不會成功（密碼錯誤、名稱不能用），不再重新連線。
var errRefused = errors.New("伺服器拒絕")

// companionConfig 是陪玩模式的設定。
type companionConfig struct {
	addr     string
	owner    string // 主人的角色名稱；只聽這個角色的命令、只接受他的組隊與交易
	password string
	names    []string // 角色名稱；帳號已經有角色時沿用原本的
	titles   []string // 稱號，順序和 names 一樣；空的就不設
	prefix   string   // 帳號名稱的開頭，後面接 01、02…
	bots     int
	skip     int           // 前面幾個不上線，已經有另一個程式讓他們在線上
	duration time.Duration // 0 = 一直到按下 Ctrl+C
	goal     int           // 先各自練到這一級再去找主人；0 = 不用
	lone     int           // 在村莊附近練功的人，每一百個有幾個不編隊、自己練
	status   time.Duration // 每隔多久印出所有人的近況；0 = 不印
	notes    string        // 記錄各地練功效率的檔案；空的 = 不存
	join     time.Duration // 每隔多久讓下一個上線
	settle   time.Duration // 剛建立新帳號時，隔多久才讓下一個上線

	mentors      int    // 另外幾個很強的人，帶其他人練功
	mentorPrefix string // 他們的帳號開頭
	wardens      int    // 再另外幾個很強的人，跟著別的隊伍保護他們
	wardenPrefix string // 他們的帳號開頭
	escort       bool   // 那些很強的人要不要帶隊與保護別人；不用時自己練功

	secede map[string]string // 血盟 → 留下的盟主；那裡其他很強的王族退團自己創血盟。空的代表沒有人退
}

func (c companionConfig) validate(addrGiven bool) error {
	switch {
	case !addrGiven:
		return errors.New("陪玩模式會建立帳號與角色，必須用 -addr 指定伺服器")
	case c.owner == "":
		return errors.New("必須用 -owner 指定你的角色名稱")
	case c.password == "":
		return fmt.Errorf("必須用環境變數 %s 或 -password 指定機器人帳號的密碼", passwordEnv)
	case c.bots > maxCompanions:
		return fmt.Errorf("-play 最多 %d 個", maxCompanions)
	case c.skip < 0 || c.skip >= c.bots:
		return errors.New("-skip 要在 0 到 -play 之間")
	case c.join < 0 || c.settle < 0:
		return errors.New("-join 與 -settle 不能小於 0")
	case c.duration < 0:
		return errors.New("-duration 不能小於 0")
	case c.goal < 0 || c.status < 0:
		return errors.New("-level 與 -status 不能小於 0")
	case c.lone < 0 || c.lone > 100:
		return errors.New("-lone 要在 0 到 100 之間")
	}
	return cmp.Or(c.validateMentors(), c.validateWardens())
}

// newCompanionConfig 由命令列參數組出設定。密碼不使用內建的預設值，免得帳號被人猜到。
func newCompanionConfig(addr, owner, password, names string, bots int, duration time.Duration) companionConfig {
	cfg := companionConfig{addr: addr, owner: owner, password: os.Getenv(passwordEnv), prefix: "buddy", bots: bots, join: joinEvery, settle: settleIn}
	if flagGiven("password") {
		cfg.password = password
	}
	if flagGiven("prefix") {
		cfg.prefix = flag.Lookup("prefix").Value.String()
	}
	if flagGiven("duration") {
		cfg.duration = duration
	}
	for name := range strings.SplitSeq(names, ",") {
		if name = strings.TrimSpace(name); name != "" {
			cfg.names = append(cfg.names, name)
		}
	}
	return cfg
}

var defaultNames = []string{
	"小麥茶", "阿橘", "夜貓子", "布丁狗狗", "風鈴草", "老王賣瓜", "月光餅", "鐵板燒",
	"青木瓜", "雪花冰", "不想上班", "米血糕", "北極星星", "打瞌睡", "芋頭酥",
	"柚子皮", "下雨天", "烤地瓜", "貓頭鷹", "小魚乾",
	"珍珠奶茶", "蔥油餅", "臭豆腐", "仙草凍", "豆花妹", "麻糬球", "鹽酥雞", "滷肉飯",
	"蚵仔煎", "鳳梨酥", "綠豆湯", "紅豆餅", "愛玉冰", "棉花糖", "爆米花", "牛軋糖",
	"太陽餅", "花生湯", "地瓜球", "車輪餅", "大腸麵線", "胡椒餅", "潤餅捲", "刈包哥",
	"冬瓜茶", "楊桃汁", "酸梅湯", "金桔檸檬", "百香果", "火龍果", "釋迦頭", "蓮霧仔",
	"芭樂籽", "龍眼乾", "山竹殼", "水蜜桃", "星期五", "放暑假", "睡過頭", "加班中",
	"等下班", "忘記帶傘", "曬棉被", "追垃圾車", "搭末班車", "逛夜市", "吹冷氣", "騎單車",
	"大頭貼", "紙飛機", "竹蜻蜓", "彈珠汽水", "戰鬥陀螺", "溜滑梯", "盪鞦韆", "跳房子",
	"小刺蝟", "胖企鵝", "黑面琵鷺", "石虎寶寶", "穿山甲", "梅花鹿", "台灣獼猴", "綠蠵龜",
	"白海豚", "藍鵲", "獨角仙", "螢火蟲", "寄居蟹", "招潮蟹", "彈塗魚", "飛鼠",
	"蒲公英", "含羞草", "油桐花", "相思豆", "月桃葉", "銀杏果", "仙人掌", "多肉植物",
}

// companionClasses 依序分配給每個機器人：騎士、法師、妖精、王族、黑暗妖精、龍騎士、幻術師。
var companionClasses = []int{1, 3, 2, 0, 4, 5, 6}

// classFor 是第 i 個機器人的職業。
func classFor(i int) int {
	if i < royalCrew {
		return companionClasses[i%len(companionClasses)]
	}
	if i >= royalAgain && i < royalEnd && (i-royalAgain)%clanMost == 0 {
		return classRoyal
	}
	common := slices.DeleteFunc(slices.Clone(companionClasses), func(class int) bool { return class == classRoyal })
	return common[(i-royalCrew)%len(common)]
}

func (c companionConfig) name(i int) string {
	if i < len(c.names) {
		return c.names[i]
	}
	if i < len(defaultNames) {
		return defaultNames[i]
	}
	k := i - len(defaultNames)
	moods := nameMoods
	for _, more := range [][]string{moreMoods, extraMoods, lateMoods, lastMoods, spareMoods, finalMoods, moreTrades} { // 個數都和動物互質，前「心情×動物」個不會重複
		most := len(moods) * len(nameAnimals)
		if k < most {
			break
		}
		k, moods = k-most, more
	}
	return moods[k%len(moods)] + nameAnimals[k%len(nameAnimals)]
}

// 內建名稱用完以後，用心情加動物湊出來。
var (
	nameMoods = []string{
		"愛睏", "貪吃", "迷路", "害羞", "開心", "發呆", "暴走", "淡定", "勤勞", "偷懶", "好奇", "嘴饞", "怕冷", "快樂",
	}
	// 下面幾組是前一組用完以後才用的，前面的人名字不會跟著變。
	moreMoods = []string{
		"賴床", "早起", "挑食", "打呼", "想家", "散步", "唱歌", "跳舞", "調皮", "機靈", "安靜",
		"溫柔", "健忘", "失眠", "路過", "慢跑", "大方", "微笑", "聽話", "認真", "淘氣", "聰明",
	}
	extraMoods = []string{
		"吃飽", "逛街", "看海", "爬山", "游泳", "釣魚", "種花", "畫畫", "寫詩", "彈琴", "吹風", "淋雨", "賞月",
		"追星", "喝茶", "煮飯", "烤肉", "織布", "打鼓", "堆雪", "放空", "冒險", "勇敢", "樂觀", "害怕", "謙虛",
	}
	lateMoods = []string{
		"午睡", "晨跑", "騎車", "滑雪", "划船", "露營", "採茶", "摘花", "做夢", "拍照", "買菜", "洗碗", "掃地",
		"澆花", "念書", "考試", "上學", "加班", "出差", "搭車", "排隊", "問路", "投籃", "跳繩", "下棋", "猜拳",
		"抓蟲", "曬衣", "捏陶", "剪紙", "折紙", "打球", "踢球", "練功", "搬家", "尋寶", "挖礦",
	}
	lastMoods = []string{
		"怕熱", "怕黑", "怕癢", "愛笑", "愛哭", "愛吃", "愛玩", "愛美", "嗜睡", "熬夜", "晚睡", "打盹", "伸腰",
		"泡湯", "泡茶", "煮湯", "包粽", "烤餅", "切菜", "炒飯", "吃麵", "吃冰", "喝湯", "喝水", "刷牙", "洗臉",
		"洗澡", "梳頭", "剪髮", "戴帽", "穿鞋", "撐傘", "看書", "看戲", "聽歌", "吹笛", "拉琴", "敲鑼", "放炮",
		"提燈", "猜謎", "抽籤", "許願", "數羊", "數錢", "存錢", "砍柴", "挑水", "種田", "插秧", "割稻", "養雞",
		"牧羊", "放牛", "撿柴", "撿貝", "抓蝦", "潛水", "衝浪", "跳傘", "攀岩", "溜冰", "射箭", "騎馬",
	}
	spareMoods = []string{
		"怕生", "怕鬼", "怕痛", "怕吵", "愛鬧", "愛唱", "愛跳", "愛跑", "愛買", "愛逛", "愛聊", "愛問", "早睡",
		"補眠", "夢遊", "翻身", "揉眼", "眨眼", "皺眉", "嘟嘴", "點頭", "搖頭", "揮手", "拍手", "招手", "踏步",
		"倒立", "翻滾", "側翻", "蹲馬", "練拳", "舉重", "拔河", "賽跑", "登山", "健走", "涉水", "渡河", "撈魚",
		"撒網", "烤魚", "煎蛋", "蒸糕", "揉麵", "切瓜", "剝蝦", "啃瓜", "嚼糖", "舔糖", "喝粥", "吃粽", "嗑瓜",
		"熬湯", "磨豆", "縫衣", "補鞋", "繡花", "編籃", "刻印", "磨墨", "練字", "抄書", "背詩", "吟詩", "說書",
		"變臉", "演戲", "搭棚", "掛燈", "點燈", "掃雪", "看雪", "看星", "看雲", "聽雨", "聽風", "追風", "追雲",
		"捕蝶", "摘果", "採菇", "採蜜",
	}
	finalMoods = []string{
		"刷鍋", "擦窗", "拖地", "疊被", "鋪床", "關燈", "開窗", "敲門", "按鈴", "倒茶", "端盤", "擺碗", "夾菜",
		"盛飯", "淘米", "洗米", "包餃", "炸蝦", "滷蛋", "醃瓜", "釀酒", "榨汁", "削梨", "剝橘", "嚐鮮", "試吃",
		"外帶", "趕集", "殺價", "擺攤", "收攤", "結帳", "排班", "打卡", "開會", "請假", "補假", "放假", "返鄉",
		"搭船", "轉車", "靠岸", "拉網", "補網", "餵魚", "餵貓", "遛狗", "牽牛", "趕羊", "騎驢", "養蠶", "採桑",
		"紡紗", "染布", "裁衣", "納涼", "曬穀", "磨刀", "鑄劍", "拉弓", "舞劍", "舞獅", "划拳", "踢毽", "撈月",
		"賞花", "聞香",
	}
	moreTrades = []string{
		"修屋", "鋪路", "搭橋", "挖井", "築牆", "砌磚", "刷漆", "裝燈", "修車", "補胎", "送信", "送貨", "搬貨",
		"秤米", "量布", "記帳", "盤點", "進貨", "出攤", "叫賣", "揀豆", "曬鹽", "晾網", "修船", "掌舵", "搖櫓",
		"升帆", "守夜", "巡山", "護林", "植樹", "除草", "施肥", "收麥", "打穀", "磨麵", "烘焙", "燉肉", "清蒸",
		"涼拌", "醃菜", "曬柿", "採蓮", "摘瓜", "挖筍", "撿菇", "牧鵝", "養蜂", "取蜜", "剪毛", "紮染", "刺繡",
		"雕花", "燒窯", "吹糖", "捏麵", "寫信", "讀報", "寄書", "對詩", "猜字", "投壺", "蹴鞠", "放鳶", "踏青",
		"泛舟", "觀潮",
	}
	nameAnimals = []string{
		"河馬", "松鼠", "柴犬", "橘貓", "水獺", "企鵝", "刺蝟", "兔子", "烏龜", "狐狸", "浣熊", "鸚鵡", "山羊", "熊貓", "海豹",
	}
)

// crew 是同一批機器人共用的東西。
type crew struct {
	cfg     companionConfig
	maps    *data.MapDataTable
	sprites *data.SprTable
	batters sync.Map // batterKey → 平均傷害；同職業同等級的人共用，不用每個人都擲一次骰
	// 下面這些估值只看鍵裡的條件，全體共用；dealt 是大家實際打出的傷害。
	spells        shelf[spellKey, float64]
	rates         shelf[batterKey, float64] // 公式算出的每次平均傷害
	dealt         shelf[batterKey, tally]
	blows         shelf[blowKey, float64] // 公式算出的怪物每次平均傷害
	hexes         shelf[hexKey, float64]  // 怪物的魔法打自己的平均傷害
	blasts, jolts shelf[hurtKey, float64] // 範圍魔法、最痛的一次魔法
	book          *handbook
	war           warroom        // 攻城的戰況與各血盟的目標
	fund          fund           // 血盟倉庫的帳本
	scars         scars          // 誰在大洞穴倒下過
	graves        graves         // 哪些地監太危險，見 companion_graves.go
	duds          duds           // 哪些怪物怎麼打都沒有傷害
	seals         map[place]bool // 走不進去的門，見 sealed
	sealOnce      sync.Once

	mu       sync.Mutex
	drawing  atomic.Bool           // 有人正在重畫快照
	members  map[string]*companion // 角色名稱 → 機器人
	claims   map[string]claim
	founded  atomic.Pointer[time.Time]  // 最近一次建立新帳號
	posts    map[string]post            // 角色名稱 → 近況
	dangers  []danger                   // 最近有人被圍攻倒下的地方
	census   map[int]census             // handbook.spots 的位置 → 最近有人看到那裡有幾隻怪物
	harvests map[place]harvest          // 每一帶實際練功的效率
	feats    map[place]harvest          // 帶隊的人在每一帶的效率，和一般人差很多
	kited    kiting                     // 邊退邊打實際受的傷
	squads   map[string]member          // 隊員 → 隊長；只用 follow、part 修改
	mentors  map[string]bool            // 帶隊的人
	wards    map[string]ward            // 護衛 → 他負責的隊伍
	bands    map[string]map[string]bool // 隊長 → 隊員，和 squads 一致；不用每次都掃過所有人
	lodgings map[string]lodging         // 角色名稱 → 基地
	weaned   map[string]bool            // 新手區太擠，提早離開的人
	sorties  map[string]time.Time       // 最近一次在地下練功是什麼時候，見 companion_delve.go
	idled    map[string]time.Time       // 湊不齊隊伍的人，什麼時候以後才再排他去地下
	treks    map[string]int             // 出發了還沒走到的隊長 → 要去的基地
	lands    lands                      // 哪些地方走得到
	trails   trails                     // 哪些路段真的走得到，見 companion_trail.go
	exodus   exodus                     // 等著一起離開大洞穴的人，見 companion_cavebound.go
	hails    hails                      // 等著被盟友叫出大洞穴的人，見 companion_hail.go
	roads    roads                      // 哪裡到哪裡好走
	lanes    lanes                      // 哪些地方是窄路
	clans    map[string]string          // 角色名稱 → 血盟
	visits   map[string]visit           // 王族 → 正要去找他的人

	mishaps  []mishap  // 最近有誰倒下
	hushTill time.Time // 這個時間之前主人要大家安靜

	owner     profile
	ownerID   int32 // 主人的角色編號
	ownerAt   place // 主人最後出現的地方
	ownerSeen time.Time
	ownerStir time.Time            // 主人最近一次走動、說話或動手
	keeper    string               // 主人停下來時留在他身邊的機器人
	partySeen time.Time            // 最近一次由隊伍通報得知主人的位置
	dismissed bool                 // 主人說過自由活動，看到他時不要自己跟上
	online    bool                 // 上次查詢時主人在線上
	toldAt    place                // 主人說過自己在這裡
	askedAt   time.Time            // 上次問主人在哪
	toldBy    time.Time            // 到什麼時候以前算數
	looked    map[string]time.Time // 村莊 → 上次有人去那裡找主人
	offer     offer                // 等主人答應的提議
	topic     topic                // 主人剛剛聊到的東西
	pickups   map[int32]pickup
	labels    sync.Map        // 地上看到的名稱 → 是哪一種道具，見 labelled
	alms      map[string]alms // 隊員 → 別人留給他的東西
	room      room
	spoken    []utterance           // 主人剛剛說的話，沒聽到的隊友由這裡得知
	notes     []note                // 請隊友轉達給主人的話
	choices   map[string]choice     // 每件事說好由誰做
	board     atomic.Pointer[board] // 人多時看的近況快照，見 glimpse
	lastCount *headcount            // 全體的統計，見 count
	cave      gauge                 // 隱藏之谷地監要開幾個位子
	isle      gauge                 // 說話之島要讓幾個人留下來
	seats     seating               // 出征的地方各開幾個位子
	turnover  atomic.Int64          // 名單改過幾次
	calls     callbook              // 說過的話叫了誰
}

type claim struct {
	count int
	until time.Time
}

func (c *crew) join(b *companion) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.members[b.charName] = b
	c.turnover.Add(1)
	if b.mentor && !b.warden {
		if c.mentors == nil {
			c.mentors = map[string]bool{}
		}
		c.mentors[b.charName] = true
	}
}

func (c *crew) leave(b *companion) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.members[b.charName] == b {
		delete(c.members, b.charName)
		c.turnover.Add(1)
		delete(c.posts, b.charName)
		delete(c.wards, b.charName)
	}
}

func (c *crew) member(name string) *companion {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.members[name]
}

// claim 讓同一件事最多 limit 個機器人回應，避免大家同時說一樣的話。
func (c *crew) claim(key string, limit int, now time.Time) bool {
	return c.claimFor(key, limit, now, 5*time.Second)
}

func (c *crew) claimFor(key string, limit int, now time.Time, hold time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, old := range c.claims {
		if now.After(old.until) {
			delete(c.claims, k)
		}
	}
	got := c.claims[key]
	if got.count >= limit {
		return false
	}
	c.claims[key] = claim{got.count + 1, now.Add(hold)}
	return true
}

// runCompanions 讓機器人陸續上線，直到按下 Ctrl+C 或時間到。
func runCompanions(cfg companionConfig) error {
	fmt.Println("載入地圖與動作資料…")
	maps, err := data.LoadMapData("data/yaml/map_list.yaml", "map")
	if err != nil {
		return fmt.Errorf("載入地圖（請在專案根目錄執行）: %w", err)
	}
	if maps.Count() == 0 {
		return errors.New("找不到地圖檔，請在專案根目錄執行")
	}
	sprites, err := data.LoadSprTable("data/yaml/spr_action.yaml")
	if err != nil {
		return fmt.Errorf("載入動作資料: %w", err)
	}
	book, err := loadHandbook()
	if err != nil {
		return err
	}
	book.fit(maps)
	if err := book.fortify(maps); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if cfg.duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.duration)
		defer cancel()
	}

	fmt.Printf("陪玩模式：%d 個機器人連到 %s，主人是 %s。按 Ctrl+C 讓他們下線。\n", cfg.bots-cfg.skip, cfg.addr, cfg.owner)
	team := &crew{cfg: cfg, maps: maps, sprites: sprites, book: book, members: map[string]*companion{}, claims: map[string]claim{}}
	switch strong := cfg.mentors + cfg.wardens; {
	case strong > 0 && !cfg.escort:
		fmt.Printf("另外 %d 個（%s、%s 開頭的帳號）自己練功。\n", strong, cfg.mentorPrefix, cfg.wardenPrefix)
	case strong > 0:
		fmt.Printf("另外 %d 個（%s 開頭的帳號）帶其他血盟的人練功。\n", cfg.mentors, cfg.mentorPrefix)
		fmt.Printf("再另外 %d 個（%s 開頭的帳號）當護衛，保護其他血盟的隊伍。\n", cfg.wardens, cfg.wardenPrefix)
	}
	if cfg.total()-cfg.skip > roomyTeam {
		fmt.Printf("注意：伺服器預設同一 IP 最多 %d 條連線（max_connections_per_ip），要留一條給自己。\n", sameIP)
	}
	if cfg.status > 0 {
		go team.watch(ctx.Done(), cfg.status)
	}
	if cfg.notes != "" {
		if err := errors.Join(team.recallAll(cfg.notes), team.fund.open(ledgerPath(cfg.notes, cfg.prefix)), team.scars.open(scarsPath(cfg.notes)), team.seats.open(seatsPath(cfg.notes))); err != nil {
			return err
		}
		stopNotes := team.jot(cfg.notes)
		defer stopNotes()
	}
	var running sync.WaitGroup
	var refused sync.Map
	for k := range cfg.total() - cfg.skip {
		if k > 0 && !team.queue(ctx) { // 陸續上線
			break
		}
		i := cfg.turn(k)
		running.Go(func() {
			if err := team.keepOnline(ctx, i); err != nil {
				refused.Store(i, err)
			}
		})
	}
	running.Wait()
	failed := 0
	refused.Range(func(_, _ any) bool { failed++; return true })
	if failed > 0 {
		return fmt.Errorf("有 %d 個機器人無法登入", failed)
	}
	fmt.Println("機器人都下線了")
	return nil
}

// turn 是第 k 個輪到誰上線：帶隊的人與護衛先，再來是其他人。
func (c companionConfig) turn(k int) int {
	if strong := c.mentors + c.wardens; k >= strong {
		return c.skip + k - strong
	}
	return c.bots + k
}

// queue 等到可以讓下一個上線：剛建立新帳號時等久一點。ctx 先結束時回傳 false。
func (c *crew) queue(ctx context.Context) bool {
	if !sleep(ctx, c.cfg.join) {
		return false
	}
	if last := c.founded.Load(); last != nil {
		return sleep(ctx, c.cfg.settle-time.Since(*last))
	}
	return true
}

// sleep 等待 d；ctx 先結束時回傳 false。
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// keepOnline 讓第 i 個機器人保持在線，斷線就重新連線；伺服器明確拒絕時才放棄。
func (c *crew) keepOnline(ctx context.Context, i int) error {
	account := c.cfg.account(i)
	wait, refusals := reconnectMin, 0
	for ctx.Err() == nil {
		start := time.Now()
		err := c.session(ctx, account, i)
		if ctx.Err() != nil {
			return nil
		}
		fmt.Printf("[%s] 離線：%v\n", account, err)
		if errors.Is(err, errRefused) {
			if refusals++; refusals >= refusedMost {
				return err
			}
			sleep(ctx, refusedWait+time.Duration(i%10)*settleIn)
			continue
		}
		if time.Since(start) > reconnectMax {
			wait, refusals = reconnectMin, 0
		}
		sleep(ctx, wait)
		wait = min(wait*2, reconnectMax)
	}
	return nil
}

// session 登入一次，直到斷線或 ctx 結束。
func (c *crew) session(ctx context.Context, account string, i int) error {
	tc, err := dialServer(c.cfg.addr, account)
	if err != nil {
		return err
	}
	defer tc.close()
	b := newCompanion(tc, c, c.cfg.class(i))
	b.veteran = c.cfg.isMentor(i)
	b.mentor, b.warden = b.veteran && c.cfg.escort, c.cfg.isWarden(i) && c.cfg.escort
	if i < len(c.cfg.titles) {
		b.honor = strings.TrimSpace(c.cfg.titles[i])
	}
	b.number = i
	if err := b.enter(account, c.cfg.password, c.cfg.name(i), byte(i%2)); err != nil {
		return err
	}
	c.join(b)
	defer c.leave(b)
	fmt.Printf("[%s] %s 上線\n", account, b.charName)

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	received := make(chan struct{})
	go func() {
		defer close(received)
		cancel(tc.receiveAll(b.observe))
	}()
	b.live(ctx)
	tc.close() // 伺服器發現斷線就會存檔
	<-received
	return context.Cause(ctx)
}

// enter 登入並進入世界，帳號沒有角色就建立一個。
func (b *companion) enter(account, password, name string, sex byte) error {
	if err := b.TestConnection(); err != nil {
		return fmt.Errorf("握手: %w", err)
	}
	if err := b.TestLogin(account, password); err != nil {
		if errors.Is(err, errWrongPassword) {
			return fmt.Errorf("%w：帳號 %s 的密碼不對，或伺服器沒有開放自動建立帳號", errRefused, account)
		}
		return fmt.Errorf("登入: %w", err)
	}
	err := b.TestCharList()
	if errors.Is(err, errNoCharacter) && b.elite() {
		return fmt.Errorf("%w：帶隊的帳號 %s 沒有角色", errRefused, account)
	}
	if errors.Is(err, errNoCharacter) {
		now := time.Now()
		b.crew.founded.Store(&now)
		err = b.createCompanion(name, sex)
	}
	if err != nil {
		return fmt.Errorf("角色: %w", err)
	}
	b.charName = b.charNames[0]
	if len(b.classes) > 0 { // 照角色真正的職業，不是照編號猜的
		b.class = b.classes[0]
	}
	b.secession()
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_ENTER_WORLD)
	w.WriteS(b.charName)
	return b.sendPacket(w)
}

// createCompanion 建立角色；名稱被用走時在後面加數字。
func (b *companion) createCompanion(name string, sex byte) error {
	const nameExists = 6
	try := name
	for n := 2; ; n++ {
		reason, err := b.createCharacter(try, byte(b.class), sex, companionStats(b.class))
		if err != nil {
			return err
		}
		if reason == charCreated {
			return nil
		}
		if reason != nameExists || n > 9 {
			return fmt.Errorf("%w：不能建立角色 %s（代碼 %d）", errRefused, try, reason)
		}
		try = fmt.Sprintf("%s%d", name, n)
	}
}

// companionStats 分配自由點數：一半給主要能力，其餘給體質；法師先把精神加到 17，回魔快三倍。
// 幻術師的武器奇古獸在一般商店買不到，只能拿斧頭，所以和其他近戰職業一樣加力量。
// 順序是力、敏、體、精、魅、智。
func companionStats(class int) [6]byte {
	d := cmp.Or(charcalc.CreateData(class), charcalc.CreateData(1))
	stats := [6]int{d.BaseSTR, d.BaseDEX, d.BaseCON, d.BaseWIS, d.BaseCHA, d.BaseINT}
	const strength, dexterity, con, wisdom, intel, highest = 0, 1, 2, 3, 5, 18
	left := d.BonusAmount
	raise := func(stat, to, most int) {
		n := min(max(to-stats[stat], 0), most, left)
		stats[stat] += n
		left -= n
	}
	switch class {
	case classWizard:
		raise(wisdom, 17, left)
		raise(intel, highest, left)
	case classElf: // 弓的傷害與命中看敏捷
		raise(dexterity, highest, left/2)
	default:
		raise(strength, highest, left/2)
	}
	raise(con, highest, left)
	raise(strength, highest, left)
	var out [6]byte
	for i, v := range stats {
		out[i] = byte(v)
	}
	return out
}

const (
	classRoyal       = 0
	classKnight      = 1
	classElf         = 2
	classWizard      = 3
	classIllusionist = 6
)

// jitter 讓間隔前後差一點，動作才不會整齊得不自然。
func jitter(d time.Duration) time.Duration {
	return d + rand.N(d/5+1)
}
