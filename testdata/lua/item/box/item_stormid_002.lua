-----------------------------------------
-- @ 脚本名称: item/box/item_stormid_002.lua
-- @ 脚本功能: 内功突破要诀包裹（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：可开出冰心决、毒蛤经、混元功、血海刀罡任意一页突破要诀 / 快打开看看！
-- 分支（随机取一）：
--   随机取一 → 随机取一：毒蛤经×1; 混元功×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "newxjmgguj_ng_jh_205", 1 }, { "newxjmgguj_ng_jh_108", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("item_stormid_002", item, target, RULE)
end
