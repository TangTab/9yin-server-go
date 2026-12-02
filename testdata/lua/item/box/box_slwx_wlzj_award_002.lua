-----------------------------------------
-- @ 脚本名称: item/box/box_slwx_wlzj_award_002.lua
-- @ 脚本功能: 围炉煮酒第二位奖励（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开后可获得万象点*450、侠恶道兑换令*20、不同九阴志可获的不同量的混元易筋丹和雪莲丹 / 九阴志“天心取米”事件开启，有概率获得琉璃符（血刀堂）、琉璃符（五仙教）、琉璃符（神机营） / 使用条件：需要江湖名俊 / 右键打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：琉璃符（血刀堂）×1; 琉璃符（五仙教）×1; 琉璃符（神机营）×1
-- 各支都发：万象点×450; 侠恶道兑换令×20; 雪莲丹×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "add_prop_item00024", 450 }, { "item_mind_guanjian_001", 20 }, { "additem_0020", 1 } },
    branches = {
        { when = "else",
          pick = { { "item_yswj_xdt", 1 }, { "item_yswj_wxj", 1 }, { "item_yswj_sjy", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_slwx_wlzj_award_002", item, target, RULE)
end
