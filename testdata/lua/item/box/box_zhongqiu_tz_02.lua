-----------------------------------------
-- @ 脚本名称: item/box/box_zhongqiu_tz_02.lua
-- @ 脚本功能: 中秋捕兔大行动礼袋（二）（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：中秋活动礼盒，打开可获得金元再生丹1个、挑战令5个、寒鸦草1个、粗制宵练丹5个中的一种。 / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：金元再生丹×1; 挑战令×5; 寒鸦草×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "item_clone_damage0", 1 }, { "tiguan_reset_item_01", 5 }, { "growitem_1", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_zhongqiu_tz_02", item, target, RULE)
end
