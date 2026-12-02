-----------------------------------------
-- @ 脚本名称: item/box/box_summerjh_xk_003.lua
-- @ 脚本功能: 勤学礼包(三)（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 新版赠礼(三)，内含：百晓生兵录（上等）*15、混元易筋丹*10，有机会获得武学宝盒*1、古谱残卷包*1。
-- 分支（随机取一）：
--   随机取一 → 随机取一：武学宝盒×1; 古谱残卷包×1
-- 各支都发：百晓生兵录(上等)×15; 混元易筋丹×10
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "binglu113", 15 }, { "faculty_event_02", 10 } },
    branches = {
        { when = "else",
          pick = { { "box_daily_skill", 1 }, { "box_kxhd_gpcjb_001", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_summerjh_xk_003", item, target, RULE)
end
