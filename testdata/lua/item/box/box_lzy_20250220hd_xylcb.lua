-----------------------------------------
-- @ 脚本名称: item/box/box_lzy_20250220hd_xylcb.lua
-- @ 脚本功能: 幸运灵宠包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：精美的礼包，打开后可随机获得蟠桃*1，羽毛*1，汇气丹（1天）*1，雪莲丹*1之一。 / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：蟠桃×1; 羽毛×1; 汇气丹×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "Item_cwqy_taozi", 1 }, { "Item_cwqy_featrer", 1 }, { "zhenqi_match_002", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_lzy_20250220hd_xylcb", item, target, RULE)
end
