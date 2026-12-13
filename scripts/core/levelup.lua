-- Level up HP/MP formulas
-- Matches Java CalcStat.calcStatHp / calcStatMp

-- HP gain per level by class
-- ClassType: 0=Prince, 1=Knight, 2=Elf, 3=Wizard, 4=DarkElf, 5=DragonKnight, 6=Illusionist
local BASE_HP = { [0]=11, [1]=17, [2]=10, [3]=7, [4]=10, [5]=13, [6]=9 }

function calc_level_up_hp(class_type, con)
    local base = BASE_HP[class_type] or 10
    local hp = base + math.random(0, 1)  -- base + rand(0 or 1)
    if con > 15 then
        hp = hp + (con - 15)
    end
    if hp < 0 then hp = 0 end
    return hp
end

-- WIS -> seedY (variance range) table from Java CalcStat
local function wis_to_seed_y(wis)
    if wis == 9 or (wis >= 12 and wis <= 17) then
        return 3
    elseif (wis >= 18 and wis <= 23) or wis == 25 or wis == 26
        or wis == 29 or wis == 30 or wis == 33 or wis == 34 then
        return 4
    elseif wis == 24 or wis == 27 or wis == 28
        or wis == 31 or wis == 32 or wis >= 35 then
        return 5
    end
    return 2
end

-- WIS -> seedZ (base bonus) table from Java CalcStat
local function wis_to_seed_z(wis)
    if wis >= 33 then return 6
    elseif wis >= 29 then return 5
    elseif wis >= 25 then return 4
    elseif wis >= 21 then return 3
    elseif wis >= 15 then return 2
    elseif wis >= 10 then return 1
    end
    return 0
end

-- Class multipliers for MP gain
-- Prince=1, Knight=2/3, Elf=3/2, Wizard=2, DarkElf=3/2, DK=2/3, Illusionist=5/3
local CLASS_MP_MULT = {
    [0] = {1, 1},   -- Prince: *1
    [1] = {2, 3},   -- Knight: *2/3
    [2] = {3, 2},   -- Elf: *3/2
    [3] = {2, 1},   -- Wizard: *2
    [4] = {3, 2},   -- Dark Elf: *3/2
    [5] = {2, 3},   -- Dragon Knight: *2/3
    [6] = {5, 3},   -- Illusionist: *5/3
}

function calc_level_up_mp(class_type, wis)
    local seed_y = wis_to_seed_y(wis)
    local seed_z = wis_to_seed_z(wis)

    local mp = math.random(1, seed_y) + seed_z

    local mult = CLASS_MP_MULT[class_type]
    if mult then
        mp = math.floor(mp * mult[1] / mult[2])
    end

    if mp < 0 then mp = 0 end
    return mp
end

-- Death exp penalty（對齊 Java L1PcInstance.deathPenalty）
-- needExp = 升到下一級所需經驗（ExpTable.getNeedExpNextLevel）
--   1-10 級：0；11-44：10%；45：9%；46：8%；47：7%；48：6%；49 以上：5%
-- 扣到低於當前等級門檻時，由 Go 端反查等級並降級（Java onChangeExp → levelDown）
local DEATH_PENALTY_RATE = { [45] = 0.09, [46] = 0.08, [47] = 0.07, [48] = 0.06 }

function calc_death_exp_penalty(level, exp)
    if level < 11 then return 0 end
    local need = exp_for_level(level + 1) - exp_for_level(level)
    local rate
    if level < 45 then
        rate = 0.1
    else
        rate = DEATH_PENALTY_RATE[level] or 0.05
    end
    local penalty = math.floor(need * rate)
    if penalty > exp then penalty = exp end
    if penalty < 0 then penalty = 0 end
    return penalty
end

-- 找回死亡損失的經驗（對齊 Java L1PcInstance.resExp）
--   1-44 級：下一級所需經驗 5%；45：4.5%；46：4%；47：3.5%；48：3%；49 以上：2.5%
local RES_EXP_RATE = { [45] = 0.045, [46] = 0.04, [47] = 0.035, [48] = 0.03 }

function calc_res_exp(level)
    if level >= MAX_LEVEL then return 0 end
    local need = exp_for_level(level + 1) - exp_for_level(level)
    local rate
    if level < 45 then
        rate = 0.05
    else
        rate = RES_EXP_RATE[level] or 0.025
    end
    return math.floor(need * rate)
end

-- 向 NPC 找回經驗的費用（對齊 Java C_NPCAction "exp"）：
-- 45 級以下 等級² × 100，以上 等級² × 200；正義值 ≥ 0 時半價
function calc_res_exp_cost(level, lawful)
    local cost
    if level < 45 then
        cost = level * level * 100
    else
        cost = level * level * 200
    end
    if lawful >= 0 then cost = math.floor(cost / 2) end
    return cost
end
