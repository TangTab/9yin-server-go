-----------------------------------------
-- @ 脚本名称: item/box/box_wyjt_award_011.lua
-- @ 脚本功能: 万影镜天一等奖励包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开后可获得万影点*1500、侠恶道兑换令*40、不同九阴志可获的不同量的混元易筋丹（一天）、澜裳券（10）*2 / 九阴志“天心取米”开启后，有概率获得琉璃符（血刀堂）、琉璃符（五仙教）、琉璃符（神机营） / 使用条件：需要江湖名俊 / 右键打开
-- 分支（按九阴志阶段）：
--   九阴志“天心取米”后 → 随机取一：琉璃符（血刀堂）×1; 琉璃符（五仙教）×1; 琉璃符（神机营）×1
-- 各支都发：万影点×1500; 侠恶道兑换令×40; 澜裳券（10）×2
-- 条件值宿主读不到时取第 1 支（fallback = 0）
require("item/box/box_runtime")

local RULE = {
    on = "stage",
    fallback = 0,
    base = { { "add_prop_item00016", 1500 }, { "item_mind_guanjian_001", 40 }, { "item_wudao_repute_001", 2 } },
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
    return BoxRuntime.on_use("box_wyjt_award_011", item, target, RULE)
end
