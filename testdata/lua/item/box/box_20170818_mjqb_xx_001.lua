-----------------------------------------
-- @ 脚本名称: item/box/box_20170818_mjqb_xx_001.lua
-- @ 脚本功能: 明教奇宝（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击打开 / 必定获得圣火神将令*1，还可以获得：雪莲果*1，混元易经丹*1，侠客令*5其中之一
-- 分支（随机取一）：
--   随机取一 → 随机取一：雪莲果×1; 混元易筋丹×1
-- 各支都发：圣火神将令×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "item_20170818_mwl_xx_001", 1 } },
    branches = {
        { when = "else",
          pick = { { "additem_0011", 1 }, { "faculty_event_02", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_20170818_mjqb_xx_001", item, target, RULE)
end
