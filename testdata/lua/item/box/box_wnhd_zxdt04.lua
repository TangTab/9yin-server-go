-----------------------------------------
-- @ 脚本名称: item/box/box_wnhd_zxdt04.lua
-- @ 脚本功能: 智力答题第四重礼盒（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键使用打开 / 智力答题第四重奖励礼盒，使用后有机会获得：晨露内修丹、晨露易筋丹、青元丹、寒鸦草、镇心理气丸、仙芝菩提丹、紫灵丹、侠客令
-- 分支（随机取一）：
--   随机取一 → 随机取一：晨露内修丹×1; 晨露易筋丹×1; 青元丹×1; 寒鸦草×1; 镇心理气丸×1; 仙芝菩提丹×1; 紫灵丹×1; 侠客令×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "itm_neixiu_05", 1 }, { "faculty_zxdt_01", 1 }, { "Faculty_item_001_fc", 1 }, { "growitem_1", 1 }, { "growitem_27", 1 }, { "item_curfillvalue_guildagree_003", 1 }, { "yp_donghai_02", 1 }, { "item_Labour_Day", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_wnhd_zxdt04", item, target, RULE)
end
