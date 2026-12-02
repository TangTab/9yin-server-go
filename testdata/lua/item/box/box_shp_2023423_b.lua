-----------------------------------------
-- @ 脚本名称: item/box/box_shp_2023423_b.lua
-- @ 脚本功能: 尚武心得礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 打开后可以获得小天承丹*5，月凝内修丹（1天）*1，有几率额外获得不绑定的勤修令*1。
-- 分支（随机取一）：
--   随机取一 → 随机取一：小天承丹×5; 月凝内修丹×1
-- 各支都发：勤修令×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "item_201810_exchange", 1 } },
    branches = {
        { when = "else",
          pick = { { "lilian_escort_001", 5 }, { "itm_neixiu_02", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_shp_2023423_b", item, target, RULE)
end
