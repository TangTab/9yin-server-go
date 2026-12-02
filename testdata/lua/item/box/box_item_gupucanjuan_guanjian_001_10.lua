-----------------------------------------
-- @ 脚本名称: item/box/box_item_gupucanjuan_guanjian_001_10.lua
-- @ 脚本功能: 万影镜天排行榜奖励*10个（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键打开包裹 / 装有至宝吊坠一等、万影玉玦 / 九阴志“天心取米”开启后，可随机获得琉璃符（血刀堂）、琉璃符（五仙教）、琉璃符（神机营）
-- 分支（按九阴志阶段）：
--   九阴志“天心取米”后 → 随机取一：琉璃符（血刀堂）×1; 琉璃符（五仙教）×1; 琉璃符（神机营）×1
-- 各支都发：万影玉玦×1
-- 条件值宿主读不到时取第 1 支（fallback = 0）
require("item/box/box_runtime")

local RULE = {
    on = "stage",
    fallback = 0,
    base = { { "item_key_10985", 1 } },
    branches = {
        { when = { unk = "九阴志天心取米" },
          pick = { { "item_yswj_xdt", 1 }, { "item_yswj_wxj", 1 }, { "item_yswj_sjy", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_item_gupucanjuan_guanjian_001_10", item, target, RULE)
end
