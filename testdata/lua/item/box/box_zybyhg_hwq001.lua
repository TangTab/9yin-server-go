-----------------------------------------
-- @ 脚本名称: item/box/box_zybyhg_hwq001.lua
-- @ 脚本功能: 与会豪杰奖励包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：礼包可开出10万演武丹，有机会开出50万修为丹药或100万修为丹药，捻花功古谱残卷，太极拳古谱残卷，打狗棒古谱残卷。 / 右击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：【捻花功(古谱)】残卷×1; 【太极拳(古谱)】残卷×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "cjbook_CS_sl_lzs", 1 }, { "cjbook_CS_wd_tjq", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_zybyhg_hwq001", item, target, RULE)
end
