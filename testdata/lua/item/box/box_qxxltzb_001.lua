-----------------------------------------
-- @ 脚本名称: item/box/box_qxxltzb_001.lua
-- @ 脚本功能: 齐心协力挑战礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击使用，使用后可获得百晓生兵录（上等）*5、五蕴伏魔品*50、雪莲果*1，有机会掉落江湖内功残卷包 / 右击使用，使用后可获得百晓生兵录（上等）*5、五蕴伏魔品*50、雪莲果*1，有机会掉落江湖内功残卷包
-- 分支（随机取一）：
--   随机取一 → 随机取一：百晓生兵录(上等)×5; 五蕴伏魔品×50; 雪莲果×1; 百晓生兵录(上等)×5; 五蕴伏魔品×50; 雪莲果×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "binglu113", 5 }, { "item_exchange_xm_mark", 50 }, { "additem_0011", 1 }, { "binglu113", 5 }, { "item_exchange_xm_mark", 50 }, { "additem_0011", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_qxxltzb_001", item, target, RULE)
end
