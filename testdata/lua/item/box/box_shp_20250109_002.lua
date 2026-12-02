-----------------------------------------
-- @ 脚本名称: item/box/box_shp_20250109_002.lua
-- @ 脚本功能: 鸿运当头礼盒(1天）（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开后可以获得以下残卷中的一种：【打狗八绝(古谱)】残卷，【捻花功(古谱)】残卷，【太极拳(古谱)】残卷，【血海魔刀录(古谱)】残卷，【大力金刚指】残卷，【魅影剑法】残卷，【焚天令秘笈(古谱)】残卷，【无妄神功】残卷，【残阳功诀】残卷，【逆天邪功】残卷。 / 需江湖名俊方可打开 / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：【捻花功(古谱)】残卷×1; 【太极拳(古谱)】残卷×1; 【血海魔刀录(古谱)】残卷×1; 【大力金刚指】残卷×1; 【魅影剑法】残卷×1; 【焚天令秘笈(古谱)】残卷×1; 【无妄神功】残卷×1; 【残阳功诀】残卷×1; 【逆天邪功】残卷×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "cjbook_CS_sl_lzs", 1 }, { "cjbook_CS_wd_tjq", 1 }, { "cjbook_CS_by_xhmdl", 1 }, { "cjbook_CS_jh_chz", 1 }, { "cjbook_CS_jh_myjf", 1 }, { "cjbook_CS_xy_shl", 1 }, { "ng_cjbook_jh_201", 1 }, { "ng_cjbook_jh_202", 1 }, { "ng_cjbook_jh_208", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_shp_20250109_002", item, target, RULE)
end
