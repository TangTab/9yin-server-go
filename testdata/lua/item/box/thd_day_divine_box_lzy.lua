-----------------------------------------
-- @ 脚本名称: item/box/thd_day_divine_box_lzy.lua
-- @ 脚本功能: 第一轩任务书页包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开包裹 / 打开后获得任意岛主令*1、《勇能无惧》、《吉祥如意》、《兰亭集序》（卷一）、《侃歌》间奏中的一种物品，供第一轩弟子任务使用。
-- 分支（随机取一）：
--   随机取一 → 随机取一：《勇能无惧》×1; 《吉祥如意》×1; 《兰亭集序》（卷一）×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "hcitem_0900029", 1 }, { "hcitem_0900032", 1 }, { "hcitem_0900100", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("thd_day_divine_box_lzy", item, target, RULE)
end
