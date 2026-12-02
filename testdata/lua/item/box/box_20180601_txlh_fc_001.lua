-----------------------------------------
-- @ 脚本名称: item/box/box_20180601_txlh_fc_001.lua
-- @ 脚本功能: 体型丹药礼盒（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击使用，使用后根据角色性别可获得对应的体型道具*4，男性角色可获得伐脉易骨丹*4，女性角色可获得孕心果露*4
-- 分支（按性别）：
--   男性角色 → 伐脉易骨丹×4
--   女性角色 → 孕心果露×4
require("item/box/box_runtime")

local RULE = {
    on = "sex",
    branches = {
        { when = { prop = "Sex", eq = 1 },
          grants = { { "size_02", 4 } },
        },
        { when = { prop = "Sex", eq = 0 },
          grants = { { "size_01", 4 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_20180601_txlh_fc_001", item, target, RULE)
end
