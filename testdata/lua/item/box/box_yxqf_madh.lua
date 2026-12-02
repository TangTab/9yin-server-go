-----------------------------------------
-- @ 脚本名称: item/box/box_yxqf_madh.lua
-- @ 脚本功能: 元宵祈福礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开后可获得可雪莲丹*1，并有概率获得福、寿、安和康等卡片中的一种。 / 点击右键可打开，需要江湖名俊
-- 分支（随机取一）：
--   随机取一 → 随机取一：福×1; 寿×1; 安×1
-- 各支都发：雪莲丹×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "additem_0020", 1 } },
    branches = {
        { when = "else",
          pick = { { "item_20170203yxj_fc_001", 1 }, { "item_20170203yxj_fc_002", 1 }, { "item_20170203yxj_fc_003", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_yxqf_madh", item, target, RULE)
end
