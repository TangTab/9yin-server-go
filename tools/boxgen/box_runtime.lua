-----------------------------------------
-- @ 脚本名称: item/box/box_runtime.lua
-- @ 脚本功能: 条件开包共用运行时——各箱脚本（item/box/<箱号>.lua，tools/boxgen
--            按描述还原生成）只带一张 RULE 规则表，判定 / 选支 / 容量预检 / 发放都在这里
-----------------------------------------
-- RULE = {
--     on       = "sex",          -- 分支依据（注释与日志用）
--     fallback = 0,              -- 判定值读不到（门派 / 九阴志阶段一类未建模）时取的支下标；没有这项＝不开
--     base     = { {id, amount}, ... },          -- 各支都发
--     branches = {
--         { when = 判定, grants = { {id, amount}, ... }, pick = { {id, amount}, ... } },
--     },
-- }
-- when："else" ｜ { prop = "Sex", eq = 1 } ｜ { prop = "PowerLevel", ge = 11, le = 20 }
--      ｜ { all = { … } } ｜ { any = { … } } ｜ { ["not"] = 判定 } ｜ { unk = "…" }
-- unk 是宿主读不到的条件；any / all 上另带 unk＝组合里有一支读不到、被丢掉了。
--
-- 宿主契约（itemuselua.go）：
--   can_use 返回 0＝不可用（不读条、不扣件）；
--   on_use  返回 0＝成功；返回非 0＝发不出（如读条期间背包变满），宿主作废不扣件
--           且不禁用脚本（绝不用 error() 拒收，否则 VM 会把脚本永久禁用）。
-- 发放走 nx_container_cangive_items / nx_container_give_items（Go 开包链同一对
-- 整单预检 + 落包，放不下整单不发）。
-----------------------------------------
require("define")
require("share\\server_custom_define")

BoxRuntime = {}

local function read_prop(self, name)
    if not nx_find_property(self, name) then
        return nil
    end
    return nx_query_property(self, name)
end

local function same(a, b)
    if a == b then
        return true
    end
    local na, nb = tonumber(nx_string(a)), tonumber(nx_string(b))
    if na ~= nil and nb ~= nil then
        return na == nb
    end
    return nx_string(a) == nx_string(b)
end

local function append_grants(dst, list)
    if list == nil then
        return
    end
    for i = 1, table.getn(list) do
        local g = list[i]
        table.insert(dst, nx_string(g[1]) .. " " .. nx_string(g[2]))
    end
end

-- test(self, when) → 成立?, 判不了?
function BoxRuntime.test(self, when)
    if when == "else" then
        return true, false
    end
    if when.all ~= nil then
        local unknown = when.unk ~= nil
        for _, kid in ipairs(when.all) do
            local ok, unk = BoxRuntime.test(self, kid)
            if not ok then
                if not unk then
                    return false, false
                end
                unknown = true
            end
        end
        if unknown then
            return false, true
        end
        return true, false
    end
    if when.any ~= nil then
        local unknown = when.unk ~= nil
        for _, kid in ipairs(when.any) do
            local ok, unk = BoxRuntime.test(self, kid)
            if ok then
                return true, false
            end
            if unk then
                unknown = true
            end
        end
        if unknown then
            return false, true
        end
        return false, false
    end
    if when["not"] ~= nil then
        local ok, unk = BoxRuntime.test(self, when["not"])
        if unk then
            return false, true
        end
        return not ok, false
    end
    if when.unk ~= nil or when.prop == nil then
        return false, true
    end
    local v = read_prop(self, when.prop)
    if v == nil then
        return false, true
    end
    local ok = true
    if when.eq ~= nil then
        ok = same(v, when.eq)
    end
    if when.ne ~= nil then
        ok = not same(v, when.ne)
    end
    if when.ge ~= nil then
        ok = ok and nx_number(v) >= when.ge
    end
    if when.le ~= nil then
        ok = ok and nx_number(v) <= when.le
    end
    return ok, false
end

-- select(self, rule) → 命中的支。全不命中而过程中有判不了的条件、规则又给了
-- fallback 的，取 fallback 那支；否则 nil（这个玩家开不了这个箱）。
function BoxRuntime.select(self, rule)
    local unknown = false
    for _, br in ipairs(rule.branches) do
        local ok, unk = BoxRuntime.test(self, br.when)
        if ok then
            return br
        end
        if unk then
            unknown = true
        end
    end
    if unknown and rule.fallback ~= nil then
        return rule.branches[rule.fallback + 1]
    end
    return nil
end

-- plan(self, rule) → { "id amount", … }（发放规格）；nil＝开不了 / 这一支没有可发的。
function BoxRuntime.plan(self, rule)
    local br = BoxRuntime.select(self, rule)
    if br == nil then
        return nil
    end
    local out = {}
    append_grants(out, rule.base)
    append_grants(out, br.grants)
    local pick = br.pick
    if pick ~= nil and table.getn(pick) > 0 then
        local g = pick[math.random(1, table.getn(pick))]
        table.insert(out, nx_string(g[1]) .. " " .. nx_string(g[2]))
    end
    if table.getn(out) == 0 then
        return nil
    end
    return out
end

-- can_give(self, toolbox, rule) → 选定分支并做整单容量预检：
--   返回 1（可放）/ 0（放不下）/ -1（无命中分支或该支无内容物）。
--   含随机取一（pick）时按最坏情况校：每个候选拼上固定项都放得下才过，
--   避免预检抽到小件过了、on_use 抽到大件放不下。
function BoxRuntime.can_give(self, toolbox, rule)
    local br = BoxRuntime.select(self, rule)
    if br == nil then
        return -1
    end
    local fixed = {}
    append_grants(fixed, rule.base)
    append_grants(fixed, br.grants)
    local pick = br.pick
    if pick ~= nil and table.getn(pick) > 0 then
        local base_n = table.getn(fixed)
        for i = 1, table.getn(pick) do
            local g = pick[i]
            fixed[base_n + 1] = nx_string(g[1]) .. " " .. nx_string(g[2])
            if nx_container_cangive_items(toolbox, unpack(fixed)) == 0 then
                return 0
            end
        end
        return 1
    end
    if table.getn(fixed) == 0 then
        return -1
    end
    return nx_container_cangive_items(toolbox, unpack(fixed))
end

-- can_use 各箱脚本共用的可用性预检（不成立返回 0：不读条、不扣件）。
function BoxRuntime.can_use(item, target, rule)
    if not nx_exists(item) or nx_query_property(target, "Type") ~= TYPE_PLAYER then
        return 0
    end
    local toolbox = nx_get_container_fromconfigid(target, nx_widestr("ToolBox"))
    local fit = BoxRuntime.can_give(target, toolbox, rule)
    if fit < 0 then
        return 0
    end
    if fit == 0 then
        nx_sysinfo(target, TIPSTYPE_TIPSINFO, "12906")
        return 0
    end
    return 1
end

-- on_use 各箱脚本共用的整单发放。发不出（读条期间背包变满、分支失效）返回 1
-- 让宿主作废本次使用（不扣件、不禁用脚本）。
function BoxRuntime.on_use(box_id, item, target, rule)
    local grants = BoxRuntime.plan(target, rule)
    if grants == nil then
        nx_trace("item box: " .. nx_string(box_id) .. " no branch for this player")
        return 1
    end
    local toolbox = nx_get_container_fromconfigid(target, nx_widestr("ToolBox"))
    if nx_container_give_items(toolbox, unpack(grants)) == 0 then
        nx_trace("item box: " .. nx_string(box_id) .. " bag full on finish")
        return 1
    end
    nx_trace("item box: " .. nx_string(box_id), nx_string(rule.on), unpack(grants))
    return 0
end
