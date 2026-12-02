-----------------------------------------
-- @ 脚本名称: item/box/box_20171103_cg_fc_001.lua
-- @ 脚本功能: 赤鬼双十一活动礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击使用 / 打开可获得赤鬼（3天）、赤鬼（7天）、赤鬼（30天）中的一种 / 装有丰厚道具的礼包
-- 分支（随机取一）：
--   随机取一 → 随机取一：赤鬼（3天）×1; 赤鬼（7天）×1; 赤鬼（30天）×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "card_item_10558", 1 }, { "card_item_10559", 1 }, { "card_item_10560", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_20171103_cg_fc_001", item, target, RULE)
end
