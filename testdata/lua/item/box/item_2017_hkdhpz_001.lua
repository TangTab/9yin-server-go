-----------------------------------------
-- @ 脚本名称: item/box/item_2017_hkdhpz_001.lua
-- @ 脚本功能: 回馈兑换凭证（贰）（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：回馈兑换凭证（贰） / 使用火浣台在苏州（315 733）捐献商人处兑换所得的凭证，拥有该凭证可在捐献商人处兑换回馈礼包（贰），打开回馈礼包（贰）会获得青元丹，百花清心丹，英雄令中的一种，更有机会获得古谱残卷包（贰）*1或者古谱残卷包（贰）*10，古谱残卷包（贰）打开后将有机会获得焚天令秘籍古谱残卷，大力金刚指残卷，太极拳古谱残卷，血海魔刀录古谱残卷中的一张。
-- 分支（随机取一）：
--   随机取一 → 随机取一：青元丹×1; 百花清心丹×1; 【大力金刚指】残卷×1; 【太极拳(古谱)】残卷×1
-- 各支都发：古谱残卷包（贰）×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "box_2017_gpjxb_005", 1 } },
    branches = {
        { when = "else",
          pick = { { "Faculty_item_001_fc", 1 }, { "growitem_11", 1 }, { "cjbook_CS_jh_chz", 1 }, { "cjbook_CS_wd_tjq", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("item_2017_hkdhpz_001", item, target, RULE)
end
