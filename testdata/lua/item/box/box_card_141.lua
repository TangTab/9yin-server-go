-----------------------------------------
-- @ 脚本名称: item/box/box_card_141.lua
-- @ 脚本功能: 充值奖励背饰礼花（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开可获得任意背部饰品“蝎面邪阮”、“枫韵情阮”、“凤回首·焱”、“凤回首·淼”、“参差”、“比竹”中的一种。 / 充值奖励背饰礼花
-- 分支（随机取一）：
--   随机取一 → 随机取一：枫韵情阮×1; 凤回首·焱×1; 凤回首·淼×1; 参差×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "card_item_10526", 1 }, { "card_item_10527", 1 }, { "card_item_10528", 1 }, { "card_item_10529", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_card_141", item, target, RULE)
end
