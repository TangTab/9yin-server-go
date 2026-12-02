-----------------------------------------
-- @ 脚本名称: item/box/box_shp_2023216_a.lua
-- @ 脚本功能: 尚武包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：精美的礼包，打开后可随机获得风*1，花*1，雪*1，月*1，聚神符*1之一。 / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：风×1; 花×1; 雪×1; 月×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "item_shp_2023216_a", 1 }, { "item_shp_2023216_b", 1 }, { "item_shp_2023216_c", 1 }, { "item_shp_2023216_d", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_shp_2023216_a", item, target, RULE)
end
