-----------------------------------------
-- @ 脚本名称: item/box/box_card_129.lua
-- @ 脚本功能: 面饰礼花（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开可获得任意面具饰品“骊龙珠·明”、“骊龙珠·玉”、“凤凰翎·黯”、“凤凰翎·莹”、“诡蝶·魂”、“诡蝶·沁”、“涅槃·锦”、“涅槃·穹”中的一种。 / 面饰礼花
-- 分支（随机取一）：
--   随机取一 → 随机取一：骊龙珠·玉×1; 凤凰翎·黯×1; 凤凰翎·莹×1; 诡蝶·魂×1; 诡蝶·沁×1; 涅槃·锦×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "card_item_10764", 1 }, { "card_item_10765", 1 }, { "card_item_10766", 1 }, { "card_item_10767", 1 }, { "card_item_10768", 1 }, { "card_item_10769", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_card_129", item, target, RULE)
end
