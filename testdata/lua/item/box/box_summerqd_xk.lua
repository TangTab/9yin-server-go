-----------------------------------------
-- @ 脚本名称: item/box/box_summerqd_xk.lua
-- @ 脚本功能: 夏日签到礼盒（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 夏日签到礼盒，内含：雪莲果*1、有机会获得中级江湖情报*1、中级江湖情报*2、武学宝盒*1
-- 分支（随机取一）：
--   随机取一 → 随机取一：中级江湖情报×3; 武学宝盒×1
-- 各支都发：雪莲果×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "additem_0011", 1 } },
    branches = {
        { when = "else",
          pick = { { "TG_item_02", 3 }, { "box_daily_skill", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_summerqd_xk", item, target, RULE)
end
