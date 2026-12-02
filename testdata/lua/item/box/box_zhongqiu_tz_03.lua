-----------------------------------------
-- @ 脚本名称: item/box/box_zhongqiu_tz_03.lua
-- @ 脚本功能: 中秋捕兔大行动礼袋（三）（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：中秋活动礼盒，打开可获得混元易筋丹5个、月凝内修丹5个，五蕴伏魔品5个、御风神水（3天）中的一种，有机会额外获得中级江湖情报1个，运气极佳，可开出江南顽猴一个。 / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：混元易筋丹×5; 月凝内修丹×5; 五蕴伏魔品×5; 御风神水（3天）×1
-- 各支都发：中级江湖情报×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "TG_item_02", 1 } },
    branches = {
        { when = "else",
          pick = { { "faculty_event_02", 5 }, { "itm_neixiu_02", 5 }, { "item_exchange_xm_mark", 5 }, { "ride_windrunner_002", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_zhongqiu_tz_03", item, target, RULE)
end
