-----------------------------------------
-- @ 脚本名称: item/box/box_card_185.lua
-- @ 脚本功能: “金猴贺岁饰品”礼花（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开可获得任意绑定的饰品风物志“战旗·恶”、“战旗·狂”、“战旗·侠”、“战旗·邪”、“五谷丰登”、“火红如意”中的一种。 / 金猴贺岁饰品礼花
-- 分支（随机取一）：
--   随机取一 → 随机取一：战旗·狂×1; 战旗·侠×1; 战旗·邪×1; 五谷丰登×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "card_item_10532", 1 }, { "card_item_10533", 1 }, { "card_item_10534", 1 }, { "card_item_10627", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_card_185", item, target, RULE)
end
