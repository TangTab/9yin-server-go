-----------------------------------------
-- @ 脚本名称: item/box/box_2016sbfnjlb_fc_001.lua
-- @ 脚本功能: 【三八妇女节】欢庆礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击使用，使用后按玩家性别可获得： / 女性玩家可获得：碎银200两、忘俗(套装-翡翠)、素手凝音 / 男性玩家可获得：碎银200两、雪莲果*2
-- 分支（按性别）：
--   女性角色 → 忘俗(套装-翡翠)×1; 素手凝音×1
--   男性角色 → 雪莲果×2
require("item/box/box_runtime")

local RULE = {
    on = "sex",
    branches = {
        { when = { prop = "Sex", eq = 0 },
          grants = { { "FASHION_SUIT_G031_02", 1 }, { "card_item_10606", 1 } },
        },
        { when = { prop = "Sex", eq = 1 },
          grants = { { "additem_0011", 2 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_2016sbfnjlb_fc_001", item, target, RULE)
end
