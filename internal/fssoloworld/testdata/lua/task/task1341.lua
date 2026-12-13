-----------------------------------------
-- @ 脚本名称: task1341.lua
-- @ 脚本功能: 新手引导「营救村民」（1341）到点刷怪后的演出——谁打谁在这里配
-- @ 创建日期: 2026.12.13
-----------------------------------------
-- 引擎（npcduel.go）管追击、起手、命中和挨打反应；这个脚本只排四件事：
--   ① 玩家停住约 14 秒（on_task_wait）：横幅「有村民从村口大门逃出来了，快去保护」
--      （这时候村民还没出来）；
--   ② 约 17 秒打手出现（on_task_spawn）：当场给它挂一条延时指令占着——「2.2 秒后去
--      打玩家」。延时在身，它发现玩家只做演出、不出手；0.6 秒后村民从村里跑出来
--      （task1341_villager），改指它去追打村民（新指令覆盖旧的）；村民跑进村口大门
--      （约 3.7 秒）见打手追来，改道往湖滩；
--   ③ 打手死后 0.6 秒撤村民（on_complete_step → task1341_clear）；
--   ④ 放弃 / 失败也撤（on_task_giveup / on_task_failed）。
--
-- 官服那一场（初始账号登陆-完整引导-女），从玩家在触发器圆心停住（177.3 秒）起算：
-- 13.9 秒横幅 → 16.8 秒打手出现 → 17.4 秒村民建档、往村口大门跑 → 18.0 秒打手发现
-- 玩家 → 19.0 秒打手被指去打村民 → 20.5 秒动身去追 → 21.3 秒村民到村口大门、改道
-- → 24.7 秒开打。
-- 村民不是场景摆放的 NPC，是这一刻现建的；村民的两段路（村里 → 村口大门 → 湖滩）
-- 取自官服 35000163 的移动记录。官服样本只有这一只村民的路线，所以一步要杀多只
-- 打手时都去追它。
-- 官服村民起步和改道时各带一组原地转向记录（0x21 速度 0 的四条）和一条 m58 7
--（"clone003_2"，没解），本服只有 State 与移动记录；真机看着不顺再补。
--
-- 仓内源：internal/fssoloworld/testdata/lua/task/task1341.lua；部署时拷到数据根
-- lua/task/（TestNpcDuelTask1341Script 跑的就是这份）。要改演出（换村民模板、
-- 换路线、改成互打 nx_npc_fight_each、让打手也去打玩家 nx_npc_fight(thug, player)）
-- 改这里，不用动 Go。

local TASK_ID = 1341
local THUG_STEP = 522          -- 猎杀行 522：杀打手 NpcBorn003011 ×1
local BANNER = "Borninfo_1341_12"
local INTERCEPT_MS = 2200      -- 打手出现到被指去打村民（官服 194.1 → 196.3）
local VILLAGER_MS = 600        -- 打手出现到村民建档（官服 194.1 → 194.7）：村民晚一步出
-- 村民出村到跑进村口大门：13.5 米 / 3.5 米每秒＝3.86 秒，官服 194.8 → 198.6。引擎 3.8 秒
-- 那一拍会判到位（发停步帧），改道排在它前面一点，村民在大门口不掉头停步。
local GATE_MS = 3700
local CLEAR_MS = 600           -- 打手死后撤村民（官服 210.73 → 211.36）

-- 村民模板（打手模板 EnemyNpcRec 列的头一个）与它的路：村里 → 村口大门 → 湖滩。
local VILLAGER = "funnpcborn003004"
local FLEE = {
    from = { 137.8, 9.9, -94.9 },
    gate = { 150.5, 6.8, -99.5 }, -- 大门的地面高度 6.8（官服起步记录里的 9.9 是出发点的高度）
    beach = { 154.7, 6.8, -107.1 },
}

-- 每个玩家这一场的村民与打手（钩子之间靠它传句柄；按玩家名分）。
local stage = {}

-- 引擎还是旧的（没带上 nx_npc_fight / nx_add_countbeat）时整份脚本不动作：on_complete_step
-- 一类的钩子旧引擎也会调，别让它在里面报错。
local function ready()
    return nx_npc_fight ~= nil and nx_add_countbeat ~= nil
end

local function stageName(player)
    return nx_string(nx_query_property(player, "Name"))
end

local function clear(player)
    local st = stage[stageName(player)]
    if st == nil then
        return
    end
    for _, villager in ipairs(st.villagers) do
        if nx_exists(villager) then
            nx_destroy_self(villager)
        end
    end
    stage[stageName(player)] = nil
end

local function villagerOf(player)
    local st = stage[stageName(player)]
    local villager = st and st.villagers[1]
    if nx_exists(villager) then
        return villager
    end
    return nil
end

-- ① 玩家停住约 14 秒：只出横幅。
function on_task_wait(player, taskid, step, count)
    if not ready() or taskid ~= TASK_ID or step ~= THUG_STEP then
        return
    end
    nx_sysinfo(player, 2, BANNER)
end

-- ② 横幅后约 3 秒：打手出现。村民比打手晚 0.6 秒出（task1341_villager）。
function on_task_spawn(player, taskid, step, ...)
    if not ready() or taskid ~= TASK_ID or step ~= THUG_STEP then
        return
    end
    local name = stageName(player)
    local st = stage[name]
    if st == nil then
        st = { villagers = {}, thugs = {} }
        stage[name] = st
    end
    st.thugs = { ... }
    -- 重刷的一轮（上一只打手死了、进度没记上）：还活着的村民不重复建；上一轮的句柄
    -- 已经失效的不留着。
    if villagerOf(player) == nil then
        st.villagers = {}
    end
    -- 打手是主动怪，一出来就会盯上玩家。先挂一条延时指令占着（缺省：2.2 秒后去打玩家）：
    -- 延时在身，它发现玩家只做演出、不出手。村民出来后改指（task1341_villager）；村民
    -- 没建成的话，到点它就照这条去打玩家。
    for _, thug in ipairs(st.thugs) do
        nx_npc_fight(thug, player, INTERCEPT_MS)
    end
    nx_add_countbeat(player, "task1341_villager", VILLAGER_MS, 1)
end

-- 打手出现 0.6 秒后：村民从村里往村口大门跑；改指打手去追打它（仍是打手出现后 2.2 秒
-- 到点）；再过 3.7 秒村民跑进村口大门改道。这一场已经撤了（放弃 / 失败）就不建。
function task1341_villager(player)
    local name = stageName(player)
    local st = stage[name]
    if st == nil then
        return
    end
    local villager = villagerOf(player)
    if villager == nil then
        st.villagers = {}
        villager = nx_create_obj(VILLAGER, 0, FLEE.from[1], FLEE.from[2], FLEE.from[3], 1.9)
        if nx_exists(villager) then
            nx_moveto(villager, FLEE.gate[1], FLEE.gate[2], FLEE.gate[3], 1.9)
            table.insert(st.villagers, villager)
        end
    end
    if not nx_exists(villager) then
        return -- 村民没建成：打手到点按缺省去打玩家
    end
    for _, thug in ipairs(st.thugs) do
        nx_npc_fight(thug, villager, INTERCEPT_MS - VILLAGER_MS)
    end
    nx_add_countbeat(player, "task1341_gate", GATE_MS, 1)
end

-- 村民跑进村口大门，见打手追来，改道往湖滩（村民不会还手，只有挨打反应）。
function task1341_gate(player)
    local villager = villagerOf(player)
    if villager == nil then
        return
    end
    nx_moveto(villager, FLEE.beach[1], FLEE.beach[2], FLEE.beach[3], 2.6)
end

-- ③ 打手死后撤村民；④ 放弃 / 失败也撤。
function on_complete_step(player, task_id, subFuncId)
    if ready() and task_id == TASK_ID and subFuncId == THUG_STEP then
        nx_add_countbeat(player, "task1341_clear", CLEAR_MS, 1)
    end
end

function task1341_clear(player)
    clear(player)
end

function on_task_giveup(player, task_id)
    if task_id == TASK_ID then
        clear(player)
    end
end

function on_task_failed(player, task_id)
    if task_id == TASK_ID then
        clear(player)
    end
end
