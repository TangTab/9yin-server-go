-----------------------------------------
-- @ 脚本名称: item/box/box_zhongqiu_tz_01.lua
-- @ 脚本功能: 中秋捕兔大行动礼袋（一）（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：中秋活动礼盒,打开可获得混元易筋丹1个、月凝内修丹1个、江湖情报2个、奇珍5个中的一种，有机会额外获得交互表情一个。 / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：混元易筋丹×1; 月凝内修丹×1; 江湖情报×2
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "faculty_event_02", 1 }, { "itm_neixiu_02", 1 }, { "TG_item_01", 2 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_zhongqiu_tz_01", item, target, RULE)
end
