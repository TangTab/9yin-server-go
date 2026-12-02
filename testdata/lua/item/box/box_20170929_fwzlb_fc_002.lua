-----------------------------------------
-- @ 脚本名称: item/box/box_20170929_fwzlb_fc_002.lua
-- @ 脚本功能: 风神劲装活动礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击使用 / 打开可获得风神劲装（3天）、风神劲装（7天）、风神劲装（30天）中的一种 / 装有丰厚道具的礼包
-- 分支（随机取一）：
--   随机取一 → 随机取一：风神劲装（3天）×1; 风神劲装（7天）×1; 风神劲装（30天）×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "card_item_10471", 1 }, { "card_item_10472", 1 }, { "card_item_10473", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_20170929_fwzlb_fc_002", item, target, RULE)
end
