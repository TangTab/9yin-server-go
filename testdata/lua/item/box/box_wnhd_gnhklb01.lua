-----------------------------------------
-- @ 脚本名称: item/box/box_wnhd_gnhklb01.lua
-- @ 脚本功能: 感恩回馈礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 包装精致的礼包，打开后有机会获得雪莲丹，易筋丹，雪莲果，叶露凝金，气海凝神丹，天山雪莲果等珍贵丹药，更有机会得到金丝粉，玄玉粉。
-- 分支（随机取一）：
--   随机取一 → 随机取一：雪莲丹×1; 易筋丹×1; 雪莲果×1; 叶露凝金×1; 气海凝神丹×1; 金丝粉×1; 玄玉粉×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "additem_0020", 1 }, { "CurFillValue_item_001_fc", 1 }, { "additem_0011", 1 }, { "growitem_8", 1 }, { "Game_growitem_5", 1 }, { "equip_tihuan_501", 1 }, { "equip_tihuan_601", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_wnhd_gnhklb01", item, target, RULE)
end
