-----------------------------------------
-- @ 脚本名称: item/box/box_card_113.lua
-- @ 脚本功能: 充值奖励腰饰包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开可获得任意饰品“寒星满天”、“白玉笛”、“弄月埙”、“长短刀”、“将军令”、“破虏剑”中的一种。 / 充值奖励饰品包
-- 分支（随机取一）：
--   随机取一 → 随机取一：白玉笛×1; 弄月埙×1; 长短刀×1; 将军令×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "card_item_10613", 1 }, { "card_item_10614", 1 }, { "card_item_10612", 1 }, { "card_item_10615", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_card_113", item, target, RULE)
end
