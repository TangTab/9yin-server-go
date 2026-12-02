-----------------------------------------
-- @ 脚本名称: item/box/box_20200526_txlh_fc_001.lua
-- @ 脚本功能: 大体型丹药礼盒（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击使用，使用后根据角色性别可获得对应的体型道具*40，男性角色可获得伐脉易骨丹*40，女性角色可获得孕心果露*40（每个丹药可恢复10点体格）
-- 分支（按性别）：
--   男性角色 → 伐脉易骨丹×40
--   女性角色 → 孕心果露×40
require("item/box/box_runtime")

local RULE = {
    on = "sex",
    branches = {
        { when = { prop = "Sex", eq = 1 },
          grants = { { "size_02", 40 } },
        },
        { when = { prop = "Sex", eq = 0 },
          grants = { { "size_01", 40 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_20200526_txlh_fc_001", item, target, RULE)
end
