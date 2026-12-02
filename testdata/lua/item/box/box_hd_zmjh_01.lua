-----------------------------------------
-- @ 脚本名称: item/box/box_hd_zmjh_01.lua
-- @ 脚本功能: 茅塞顿开礼盒（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击打开 / 盒内藏有江湖高手赠予的礼物，打开后可获得叶露凝金、精致月凝内修丹，更有机会获得武学宝盒、江湖内功残卷包以及拓本碎片
-- 分支（随机取一）：
--   随机取一 → 随机取一：武学宝盒×1; 江湖内功残卷包×1; 拓本碎片×1
-- 各支都发：叶露凝金×1; 精致月凝内修丹×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "growitem_8", 1 }, { "item_lzy_cbt_yddy001", 1 } },
    branches = {
        { when = "else",
          pick = { { "box_daily_skill", 1 }, { "box_2017_gpjxb_002", 1 }, { "item_ng_cjbook_dh", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_hd_zmjh_01", item, target, RULE)
end
