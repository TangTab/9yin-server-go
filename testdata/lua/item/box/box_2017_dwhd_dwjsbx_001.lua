-----------------------------------------
-- @ 脚本名称: item/box/box_2017_dwhd_dwjsbx_001.lua
-- @ 脚本功能: 端午祭祀奖励宝箱（一）（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击打开 / 完成端午祭祀活动获得的礼包，需江湖名俊方可打开；打开后可获得精致月凝内修丹*1；也可获得混元易筋丹*5，天山雪莲果*1，五蕴伏魔品*10其中的一种。
-- 分支（随机取一）：
--   随机取一 → 随机取一：混元易筋丹×5; 天山雪莲果×1
-- 各支都发：精致月凝内修丹×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "item_lzy_cbt_yddy001", 1 } },
    branches = {
        { when = "else",
          pick = { { "faculty_event_02", 5 }, { "additem_0010", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_2017_dwhd_dwjsbx_001", item, target, RULE)
end
