-----------------------------------------
-- @ 脚本名称: item/box/box_wlzz_001.lua
-- @ 脚本功能: 武林至尊包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开后有机会获得风物志收集卡*3、紫宸丹*2、百晓生兵录（中等）*1中的一种，更有额外机会获得“修罗刀”礼花、“心佛掌”礼花或傲视双绝礼包（内含九宫剑法和鸳鸯刀法） / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：风物志收集卡×3; 紫宸丹×2
-- 各支都发：“修罗刀”礼花×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "box_sell_1510_b", 1 } },
    branches = {
        { when = "else",
          pick = { { "box_card_001", 3 }, { "zhenqi_activity_002", 2 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_wlzz_001", item, target, RULE)
end
