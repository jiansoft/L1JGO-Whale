-- Respawn (getback) location definitions
-- Map ID -> {x, y, map}

RESPAWN_LOCATIONS = {
    [0]    = { x = 32583, y = 32929, map = 0 },     -- Silver Knight Village (map 0)
    [4]    = { x = 33084, y = 33391, map = 4 },     -- Silver Knight Village (map 4)
    [2005] = { x = 32689, y = 32842, map = 2005 },  -- Talking Island (starter area)
    [70]   = { x = 32828, y = 32848, map = 70 },    -- 遺忘之島
    [350]  = { x = 33435, y = 32803, map = 4 },     -- 奇岩市場 → 奇岩
}

-- Default: Silver Knight Village (map 4)
local DEFAULT_RESPAWN = { x = 33084, y = 33391, map = 4 }

function get_respawn_location(map_id)
    return RESPAWN_LOCATIONS[map_id] or DEFAULT_RESPAWN
end

-- ======================================================================
-- 回家卷軸目的地（Java: GetbackTable + L1TownLocation）
-- map 4 主大陸依座標找最近城鎮；其他地圖依 getback 映射表
-- ======================================================================

-- 城鎮表：cx/cy 是找最近城鎮用的中心；spots 是實際落點，隨機挑一個。
-- spots 是倉庫管理員旁 2～4 格、走得到的空地（亞丁取商人最多的卡木那一處）。
-- 不可改用城鎮中心當落點：亞丁、海音、乘爾登的中心是障礙物，角色會卡住。
local TOWNS = {
    { name = "說話之島", cx = 32575, cy = 32945, map = 0, spots = {
        {32573, 32948}, {32575, 32948}, {32577, 32947}, {32573, 32946},
    } },
    { name = "銀騎士村莊", cx = 33084, cy = 33391, map = 4, spots = {
        {33079, 33399}, {33081, 33399}, {33083, 33399}, {33079, 33397},
    } },
    { name = "古魯丁", cx = 32613, cy = 32775, map = 4, spots = {
        {32616, 32802}, {32618, 32802}, {32620, 32802}, {32616, 32800},
    } },
    { name = "獸人森林", cx = 32744, cy = 32447, map = 4, spots = {
        {32744, 32446}, {32746, 32446}, {32748, 32445}, {32744, 32444},
    } },
    { name = "風木村莊", cx = 32620, cy = 33195, map = 4, spots = {
        {32611, 33189}, {32613, 33189}, {32615, 33189}, {32611, 33187},
    } },
    { name = "乘特", cx = 33050, cy = 32764, map = 4, spots = {
        {33071, 32801}, {33073, 32801}, {33075, 32801}, {33071, 32799},
    } },
    { name = "奇岩", cx = 33429, cy = 32814, map = 4, spots = {
        {33429, 32818}, {33431, 32818}, {33433, 32817}, {33429, 32816},
    } },
    { name = "海音", cx = 33600, cy = 33240, map = 4, spots = {
        {33599, 33237}, {33601, 33237}, {33603, 33236}, {33599, 33235},
    } },
    { name = "乘爾登", cx = 33720, cy = 32500, map = 4, spots = {
        {33720, 32491}, {33722, 32491}, {33724, 32491}, {33720, 32489},
    } },
    { name = "歐瑞", cx = 34050, cy = 32275, map = 4, spots = {
        {34049, 32287}, {34051, 32287}, {34053, 32287}, {34049, 32285},
    } },
    { name = "妖森", cx = 33050, cy = 32340, map = 4, spots = {
        {33077, 32336}, {33079, 32336}, {33081, 32336}, {33077, 32334},
    } },
    { name = "亞丁", cx = 34000, cy = 33140, map = 4, spots = {
        {33960, 33245}, {33962, 33245}, {33964, 33245}, {33960, 33243},
    } },
}

local TOWN_BY_NAME = {}
for _, town in ipairs(TOWNS) do
    TOWN_BY_NAME[town.name] = town
end

local function spot_in(name)
    local town = TOWN_BY_NAME[name]
    local p = town.spots[math.random(#town.spots)]
    return { x = p[1], y = p[2], map = town.map }
end

-- 非主大陸地圖→回家目的地（Java: getback 資料表）
local HOME_SCROLL_MAP = {
    -- 說話之島地下城
    [1]    = "說話之島",   -- 說話之島 1F
    [2]    = "說話之島",   -- 說話之島 2F
    [3]    = "說話之島",   -- 說話之島 3F
    -- 銀騎士系
    [5]    = "銀騎士村莊",   -- 銀騎士地下
    [6]    = "銀騎士村莊",
    -- 古魯丁地下城
    [13]   = "古魯丁",
    [14]   = "古魯丁",
    -- 乘特地下城
    [15]   = "乘特",
    [16]   = "乘特",
    -- 火焰之影地下城
    [17]   = "乘特",
    -- 奇岩地下城
    [19]   = "奇岩",
    [20]   = "奇岩",
    -- 海音地下城
    [21]   = "海音",
    [22]   = "海音",
    [23]   = "海音",
    -- 歐瑞地下城
    [24]   = "歐瑞",
    [25]   = "歐瑞",
    -- 忘卻之島
    [71]   = "說話之島",
    [72]   = "說話之島",
    -- 傲塔
    [101]  = "歐瑞",   -- 傲塔→歐瑞
    [102]  = "歐瑞",
    [103]  = "歐瑞",
    -- 象牙塔
    [26]   = "歐瑞",
    [27]   = "歐瑞",
    -- 亞丁地下城
    [28]   = "亞丁",
    -- 新手區
    [2005] = { x = 32689, y = 32842, map = 2005 },
    -- 遺忘之島
    [70]   = { x = 32828, y = 32848, map = 70 },
    -- 獸人森林
    [303]  = "獸人森林",
    -- 奇岩市場
    [350]  = "奇岩",
    -- 龍之谷
    [1005] = "歐瑞",
    [1011] = "歐瑞",
    [1017] = "歐瑞",
}

-- 計算兩點距離平方（省略開根號）
local function dist2(x1, y1, x2, y2)
    local dx = x1 - x2
    local dy = y1 - y2
    return dx * dx + dy * dy
end

-- 回家卷軸：依地圖和座標找最近城鎮（Java: GetbackTable + L1TownLocation）
function get_home_scroll_location(map_id, px, py)
    -- 非主大陸：查映射表
    if map_id ~= 4 then
        local loc = HOME_SCROLL_MAP[map_id]
        if type(loc) == "string" then
            return spot_in(loc)
        elseif loc then
            return loc
        end
        -- 未知地圖 fallback 到銀騎士
        return DEFAULT_RESPAWN
    end

    -- 主大陸（map 4）：找最近城鎮
    local best = nil
    local bestDist = math.huge
    for _, town in ipairs(TOWNS) do
        if town.map == 4 then
            local d = dist2(px, py, town.cx, town.cy)
            if d < bestDist then
                bestDist = d
                best = town
            end
        end
    end
    if best then
        return spot_in(best.name)
    end
    return DEFAULT_RESPAWN
end
