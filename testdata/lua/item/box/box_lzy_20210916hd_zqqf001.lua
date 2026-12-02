-----------------------------------------
-- @ 脚本名称: item/box/box_lzy_20210916hd_zqqf001.lua
-- @ 脚本功能: 中秋祈福包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：精美的礼包，打开后可获得“花”、“好”、“月”、“圆”四种苏绣扇其中的一种 / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：花×1; 月×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "item_shp_2023216_b", 1 }, { "item_shp_2023216_d", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_lzy_20210916hd_zqqf001", item, target, RULE)
end
