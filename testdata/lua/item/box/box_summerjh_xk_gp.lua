-----------------------------------------
-- @ 脚本名称: item/box/box_summerjh_xk_gp.lua
-- @ 脚本功能: 古谱礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 古谱礼包，内含：捻花功古谱残卷，打狗八绝古谱残卷，太极拳古谱残卷其中一个
-- 分支（随机取一）：
--   随机取一 → 随机取一：【捻花功(古谱)】残卷×1; 【打狗八绝(古谱)】残卷×1; 【太极拳(古谱)】残卷×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "cjbook_CS_sl_lzs", 1 }, { "cjbook_CS_gb_dgbf", 1 }, { "cjbook_CS_wd_tjq", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_summerjh_xk_gp", item, target, RULE)
end
