-----------------------------------------
-- @ 脚本名称: item/box/box_2016txdj_fc_001.lua
-- @ 脚本功能: 体型礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：新春佳节特制精美礼包。 / 右击使用，使用后男性角色可获得豹胎易经丸*2，女性角色可获得孕心果露*2
-- 分支（按性别）：
--   男性角色 → 〔内容未公布：?〕
--   女性角色 → 孕心果露×2
require("item/box/box_runtime")

local RULE = {
    on = "sex",
    branches = {
        { when = { prop = "Sex", eq = 1 },
        },
        { when = { prop = "Sex", eq = 0 },
          grants = { { "size_01", 2 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_2016txdj_fc_001", item, target, RULE)
end
