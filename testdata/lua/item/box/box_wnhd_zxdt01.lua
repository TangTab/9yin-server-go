-----------------------------------------
-- @ 脚本名称: item/box/box_wnhd_zxdt01.lua
-- @ 脚本功能: 智力答题第一重礼盒（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键使用打开 / 智力答题第一重奖励礼盒，使用后有机会获得：晨露内修丹、晨露易筋丹
-- 分支（随机取一）：
--   随机取一 → 随机取一：晨露内修丹×1; 晨露易筋丹×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "itm_neixiu_05", 1 }, { "faculty_zxdt_01", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_wnhd_zxdt01", item, target, RULE)
end
