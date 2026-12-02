-----------------------------------------
-- @ 脚本名称: item/box/box_wnhd_wxcy01.lua
-- @ 脚本功能: 武学残页礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 精致的礼包，打开可获得天魔追魂刀残卷或陪风刀诀残卷或傲雪凌霜掌残卷，更有机会额外获取【太极拳（古谱）】残卷，【捻花功（古谱）】残卷，【打狗八绝（古谱）】残卷。
-- 分支（随机取一）：
--   随机取一 → 随机取一：【天魔追魂刀】残卷×1; 【陪风刀诀】残卷×1; 【傲雪凌霜掌】残卷×1; 【捻花功(古谱)】残卷×1; 【打狗八绝(古谱)】残卷×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "cjbook_CS_tm_tmzhd", 1 }, { "cjbook_CS_jy_dqd", 1 }, { "cjbook_CS_em_pxcyz", 1 }, { "cjbook_CS_sl_lzs", 1 }, { "cjbook_CS_gb_dgbf", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_wnhd_wxcy01", item, target, RULE)
end
