-----------------------------------------
-- @ 脚本名称: item/box/box_20171103_hjj_fc_001.lua
-- @ 脚本功能: 横将军双十一活动礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击使用 / 打开可获得横将军（3天）、横将军（7天）、横将军（30天）中的一种 / 装有丰厚道具的礼包
-- 分支（随机取一）：
--   随机取一 → 随机取一：横将军（3天）×1; 横将军（7天）×1; 横将军（30天）×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "card_item_10552", 1 }, { "card_item_10553", 1 }, { "card_item_10554", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_20171103_hjj_fc_001", item, target, RULE)
end
