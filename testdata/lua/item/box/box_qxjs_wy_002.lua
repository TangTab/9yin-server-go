-----------------------------------------
-- @ 脚本名称: item/box/box_qxjs_wy_002.lua
-- @ 脚本功能: 玉旋子的心意（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击打开 / 礼包打开后可以获得：叶露凝金*1，翠玉内修丹*1，更有概率获得武学宝盒 *1 ，江湖内功残卷包 ，拓本碎片*1其中一种。
-- 分支（随机取一）：
--   随机取一 → 随机取一：武学宝盒×1; 江湖内功残卷包×1
-- 各支都发：叶露凝金×1; 翠玉内修丹×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "growitem_8", 1 }, { "item_lzy_smzb_yddy001", 1 } },
    branches = {
        { when = "else",
          pick = { { "box_daily_skill", 1 }, { "box_2017_gpjxb_002", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_qxjs_wy_002", item, target, RULE)
end
