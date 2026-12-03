-- testdata/lua/drop/monster_drop.lua
-- 怪物死亡掉落主规则：有数据按数据来；无数据按模式与等级随机掉装备和药品。
-- 严禁调用 error()，业务跳过直接 return 0。

local function clamp(v, lo, hi)
    if v < lo then return lo end
    if v > hi then return hi end
    return v
end

local function is_boss(npc)
    local script = nx_string(nx_query_property(npc, "Script") or "")
    if script == "BossNpc" then return true end
    local cfg = string.lower(nx_string(nx_query_property(npc, "ConfigID") or ""))
    return string.sub(cfg, 1, 4) == "boss"
end

-- 按权重表抽一个结果，weights = { {val, weight}, ... }
local function roll_weighted(weights)
    local total = 0
    for i = 1, #weights do total = total + weights[i][2] end
    if total <= 0 then return weights[1][1] end
    local r = math.random() * total
    local acc = 0
    for i = 1, #weights do
        acc = acc + weights[i][2]
        if r <= acc then return weights[i][1] end
    end
    return weights[#weights][1]
end

local NORMAL_QUALITY = { {1, 45}, {2, 35}, {3, 15}, {4, 5} }   -- 木/铜/铁/银
local BOSS_QUALITY   = { {3, 30}, {4, 40}, {5, 25}, {6, 5} }   -- 铁/银/金/玉

local function level_to_grade(level)
    if level <= 10 then
        return math.random() < 0.4 and 0 or 1 -- 新手档或 1 品
    end
    return clamp(math.floor((level + 9) / 10), 1, 11)
end

local function level_to_med_tier(level)
    return clamp(math.floor((level + 9) / 10), 1, 15)
end

local function assign_owner(npc, killer, dropbox)
    if not nx_exists(killer) then return end
    local name = nx_string(nx_query_property(killer, "Name") or "")
    if name == "" then return end
    -- 当前单人模式：仅击杀者一人（Go 序列化为无尾逗号的 PickMember）。
    -- 后续接入组队系统后，在此读取 TeamID / TeamMembers / TeamAllocMode 写入多人列表。
    nx_loot_set_owner(dropbox, { name }, 0, 0)
end

function on_npc_drop(npc, killer, dropbox)
    -- 1. 全局总开关
    local mode = nx_string(nx_loot_get_param("mode") or "normal")
    if mode == "off" then return 0 end

    -- 2. 排除训练木桩 / 一次性动态对象 / 不还手 NPC
    if nx_number(nx_query_property(npc, "Once") or 0) ~= 0 then return 0 end
    if nx_number(nx_query_property(npc, "CantAttack") or 0) ~= 0 then return 0 end

    assign_owner(npc, killer, dropbox)

    -- 3. 优先按真实掉落表数据来（rows ~= nil 即命中有效九阴掉落包；即便本次概率未中返回空表 {} 也不回落兜底）
    local drop_id = nx_string(nx_query_property(npc, "WorldDropID") or "")
    if drop_id ~= "" then
        local rows = nx_loot_roll_table(drop_id)
        if rows ~= nil then
            for i = 1, #rows do
                local r = rows[i]
                if r.id and r.amount and r.amount > 0 then
                    nx_loot_add_item(dropbox, r.id, r.amount)
                end
            end
            return 0
        end
    end

    -- 4. 无数据兜底：按模式 + 倍率 + 怪物等级随机掉装备和药品
    local ratio = tonumber(nx_loot_get_param("ratio")) or 1.0
    if ratio < 0 then ratio = 0 end
    local level = math.floor(tonumber(nx_query_property(npc, "Level")) or 1)
    if level < 1 then level = 1 end
    local boss = is_boss(npc)

    local drop_chance, equip_chance, med_min, med_max, stack_min, stack_max
    if mode == "always" then
        -- 必掉模式：每只怪必掉装备/药品，便于验证与刷装
        drop_chance = 1.0
        equip_chance = boss and 1.0 or 0.70
        med_min, med_max = 1, 2
        stack_min, stack_max = boss and 2 or 1, boss and 5 or 3
    else
        -- 适中偏保守（缺省）：普通怪 ~55% 掉 1~3 件（药为主、装备 ~12%），Boss 更高
        drop_chance = boss and 1.0 or clamp(0.55 * ratio, 0, 1)
        equip_chance = boss and clamp(0.85 * ratio, 0, 1) or clamp(0.12 * ratio, 0, 1)
        med_min, med_max = 1, 2
        stack_min, stack_max = boss and 2 or 1, boss and 5 or 3
    end

    if math.random() > drop_chance then
        return 0
    end

    local added = 0
    -- 4a. 装备抽取（Boss 在 always 下可出 1~2 件）
    local equip_rolls = (boss and mode == "always") and 2 or 1
    for _ = 1, equip_rolls do
        if math.random() <= equip_chance then
            local grade = level_to_grade(level)
            local color = roll_weighted(boss and BOSS_QUALITY or NORMAL_QUALITY)
            local eq = nx_loot_pick_equip(grade, color)
            if eq ~= nil and eq ~= "" then
                if nx_loot_add_item(dropbox, eq, 1) then
                    added = added + 1
                end
            end
        end
    end

    -- 4b. 红/蓝药抽取
    local med_rolls = math.random(med_min, med_max)
    local tier = level_to_med_tier(level)
    for _ = 1, med_rolls do
        local kind = (math.random() < 0.6) and "hp" or "mp"
        local med = nx_loot_pick_medicine(kind, tier)
        if med ~= nil and med ~= "" then
            local qty = math.random(stack_min, stack_max)
            if nx_loot_add_item(dropbox, med, qty) then
                added = added + 1
            end
        end
    end

    -- 命中 drop_chance 但极端随机全空时，保底补 1 组补血药
    if added == 0 then
        local med = nx_loot_pick_medicine("hp", tier)
        if med ~= nil and med ~= "" then
            nx_loot_add_item(dropbox, med, 1)
        end
    end
    return 0
end
