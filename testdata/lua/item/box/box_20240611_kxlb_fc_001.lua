-----------------------------------------
-- @ 脚本名称: item/box/box_20240611_kxlb_fc_001.lua
-- @ 脚本功能: 凯旋礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击使用 / 使用后可获得紫灵丹*1、青元丹*1、月凝内修丹*1、气海凝神丹*1、修补工具*2、灵枢遗策·残篇*2，且有机会可以获得经脉宝盒*1，满足九阴志条件后有机会获得银耀环宝盒*1 / 装有丰厚道具的礼包
-- 分支（随机取一）：
--   随机取一 → 随机取一：紫灵丹×1; 青元丹×1; 月凝内修丹×1; 气海凝神丹×1; 修补工具×2; 灵枢遗策·残篇×2
-- 各支都发：经脉宝盒×1; 银耀环宝盒×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "box_20240611_kxlb_fc_002", 1 }, { "box_20240611_kxlb_fc_003", 1 } },
    branches = {
        { when = "else",
          pick = { { "yp_donghai_02", 1 }, { "Faculty_item_001_fc", 1 }, { "itm_neixiu_02", 1 }, { "Game_growitem_5", 1 }, { "fixitem_002", 2 }, { "item_20240611_cz_fc_001", 2 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_20240611_kxlb_fc_001", item, target, RULE)
end
