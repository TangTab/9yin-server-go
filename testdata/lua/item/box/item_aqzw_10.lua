-----------------------------------------
-- @ 脚本名称: item/box/item_aqzw_10.lua
-- @ 脚本功能: “穆道人”攻克奖励包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 攻克“穆道人”的奖励包，打开有机会获得暗器手法、暗器制造图纸、凤凰翎、历练丹、修为丹、真气丹。
-- 分支（随机取一）：
--   随机取一 → 随机取一：凤凰翎×1; 历练丹×1; 真气丹×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "event_item_aqzw_07", 1 }, { "item_shp_2023423_002", 1 }, { "Gamety_item_zqd_001", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("item_aqzw_10", item, target, RULE)
end
