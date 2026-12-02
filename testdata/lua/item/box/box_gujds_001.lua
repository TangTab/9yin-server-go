-----------------------------------------
-- @ 脚本名称: item/box/box_gujds_001.lua
-- @ 脚本功能: 夺书礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击打开礼包，礼包内道具均绑定。 / 打开礼包后可获得：历练丹、寒鸦草、碎银、明灵丹、小灵丹的随机一种道具、功绩点*5、有机会获取金蝉脱壳（第一页）、金蝉脱壳（第二页）、金蝉脱壳（第三页）、金蝉脱壳（第四页）。
-- 分支（随机取一）：
--   随机取一 → 随机取一：历练丹×1; 寒鸦草×1; 明灵丹×1; 功绩点×5; 金蝉脱壳(第二页)×1; 金蝉脱壳(第三页)×1; 金蝉脱壳(第四页)×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "item_shp_2023423_002", 1 }, { "growitem_1", 1 }, { "faculty_yanwu_jhdw06", 1 }, { "add_prop_item00012", 5 }, { "book_CS_single_jctq02", 1 }, { "book_CS_single_jctq03", 1 }, { "book_CS_single_jctq04", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_gujds_001", item, target, RULE)
end
