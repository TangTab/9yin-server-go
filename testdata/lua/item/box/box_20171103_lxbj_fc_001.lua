-----------------------------------------
-- @ 脚本名称: item/box/box_20171103_lxbj_fc_001.lua
-- @ 脚本功能: 兰薰半锦双十一活动礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击使用 / 打开可获得兰薰半锦（3天）、兰薰半锦（7天）、兰薰半锦（30天）中的一种 / 装有丰厚道具的礼包
-- 分支（随机取一）：
--   随机取一 → 随机取一：兰薰半锦（3天）×1; 兰薰半锦（7天）×1; 兰薰半锦（30天）×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "card_item_10555", 1 }, { "card_item_10556", 1 }, { "card_item_10557", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_20171103_lxbj_fc_001", item, target, RULE)
end
