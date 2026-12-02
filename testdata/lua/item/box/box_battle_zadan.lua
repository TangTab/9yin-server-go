-----------------------------------------
-- @ 脚本名称: item/box/box_battle_zadan.lua
-- @ 脚本功能: 战场奖励（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击打开包裹 / 战场奖励，打开获得任意西域的异宝·福气蛋、西域的异宝·金龙蛋和西域的异宝·翡翠蛋。还有机会获得银锤，金锤，玉锤中的一种
-- 分支（随机取一）：
--   随机取一 → 随机取一：银锤×1; 金锤×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "item_zd_yinchui", 1 }, { "item_zd_jinchui", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_battle_zadan", item, target, RULE)
end
