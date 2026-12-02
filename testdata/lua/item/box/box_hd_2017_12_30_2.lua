-----------------------------------------
-- @ 脚本名称: item/box/box_hd_2017_12_30_2.lua
-- @ 脚本功能: 新年银蛋（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 新年银蛋开启后随机获得：百年雪莲果*1，混元易筋丹（一天）*5，百晓生兵录（上等）*5，其中之一
-- 分支（随机取一）：
--   随机取一 → 随机取一：雪莲果×1; 混元易筋丹（一天）×5; 百晓生兵录(上等)×5
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "additem_0011", 1 }, { "faculty_event_cj_02_jhwxjx", 5 }, { "binglu113", 5 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_hd_2017_12_30_2", item, target, RULE)
end
