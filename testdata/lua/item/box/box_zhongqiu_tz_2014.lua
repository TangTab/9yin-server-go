-----------------------------------------
-- @ 脚本名称: item/box/box_zhongqiu_tz_2014.lua
-- @ 脚本功能: 布徒仁的礼盒（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 布徒仁的礼盒，打开可获得金元再生丹一个，有机会获得中级江湖情报1个、五蕴伏魔品5个、混元易筋丹2个，如果您运气极佳，可能获得江南顽猴1个。
-- 分支（随机取一）：
--   随机取一 → 随机取一：中级江湖情报×1; 五蕴伏魔品×5; 混元易筋丹×2
-- 各支都发：江南顽猴×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "pet_hou_1", 1 } },
    branches = {
        { when = "else",
          pick = { { "TG_item_02", 1 }, { "item_exchange_xm_mark", 5 }, { "faculty_event_02", 2 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_zhongqiu_tz_2014", item, target, RULE)
end
