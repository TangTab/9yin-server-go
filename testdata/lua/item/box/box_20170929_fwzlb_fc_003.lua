-----------------------------------------
-- @ 脚本名称: item/box/box_20170929_fwzlb_fc_003.lua
-- @ 脚本功能: 惊神银装活动礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击使用 / 打开可获得惊神银装（3天）、惊神银装（7天）、惊神银装（30天）中的一种 / 装有丰厚道具的礼包
-- 分支（随机取一）：
--   随机取一 → 随机取一：惊神银装（3天）×1; 惊神银装（7天）×1; 惊神银装（30天）×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "card_item_10504", 1 }, { "card_item_10505", 1 }, { "card_item_10506", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_20170929_fwzlb_fc_003", item, target, RULE)
end
