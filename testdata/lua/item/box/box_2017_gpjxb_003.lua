-----------------------------------------
-- @ 脚本名称: item/box/box_2017_gpjxb_003.lua
-- @ 脚本功能: 古谱残卷礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击打开 / 精美的礼包，打开后有机会获得焚天令秘籍古谱残卷，大力金刚指残卷，打狗八绝古谱残卷，太极拳古谱残卷，捻花功古谱残卷中的一张。
-- 分支（随机取一）：
--   随机取一 → 随机取一：【大力金刚指】残卷×1; 【打狗八绝(古谱)】残卷×1; 【太极拳(古谱)】残卷×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "cjbook_CS_jh_chz", 1 }, { "cjbook_CS_gb_dgbf", 1 }, { "cjbook_CS_wd_tjq", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_2017_gpjxb_003", item, target, RULE)
end
