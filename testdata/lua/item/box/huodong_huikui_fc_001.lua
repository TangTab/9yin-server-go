-----------------------------------------
-- @ 脚本名称: item/box/huodong_huikui_fc_001.lua
-- @ 脚本功能: 回馈礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 打开后有机会获得青元丹、百花清心丹、英雄令，更有较小可能获得古谱残卷礼包。
-- 分支（随机取一）：
--   随机取一 → 随机取一：青元丹×1; 百花清心丹×1; 英雄令×1
-- 各支都发：古谱残卷礼包×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "box_2017_gpjxb_003", 1 } },
    branches = {
        { when = "else",
          pick = { { "Faculty_item_001_fc", 1 }, { "growitem_11", 1 }, { "item_xiaolaba_bangding", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("huodong_huikui_fc_001", item, target, RULE)
end
