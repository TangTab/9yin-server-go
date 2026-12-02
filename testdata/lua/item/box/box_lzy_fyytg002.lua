-----------------------------------------
-- @ 脚本名称: item/box/box_lzy_fyytg002.lua
-- @ 脚本功能: 五蕴纯阳礼袋（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 打开可获得五蕴伏魔品*200、五蕴伏魔品*100、纯阳符剑*100、纯阳符剑*50其中的一种
-- 分支（随机取一）：
--   随机取一 → 随机取一：五蕴伏魔品×300; 纯阳符剑×100
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "item_exchange_xm_mark", 300 }, { "item_exchange_xm_mark_01", 100 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_lzy_fyytg002", item, target, RULE)
end
