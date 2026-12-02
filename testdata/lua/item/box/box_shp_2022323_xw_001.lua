-----------------------------------------
-- @ 脚本名称: item/box/box_shp_2022323_xw_001.lua
-- @ 脚本功能: 血书、无面盒子（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 打开后男性角色可获得无面盒子*1，女性角色可获得血书盒子*1。 / 九阴志二内完成后方可使用。
-- 分支（按性别）：
--   男性角色 → 无面盒子×1
--   女性角色 → 血书盒子×1
require("item/box/box_runtime")

local RULE = {
    on = "sex",
    branches = {
        { when = { prop = "Sex", eq = 1 },
          grants = { { "box_20190529zjhz_fc_001", 1 } },
        },
        { when = { prop = "Sex", eq = 0 },
          grants = { { "box_20190529xshz_fc_001", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_shp_2022323_xw_001", item, target, RULE)
end
