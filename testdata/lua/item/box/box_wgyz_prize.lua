-----------------------------------------
-- @ 脚本名称: item/box/box_wgyz_prize.lua
-- @ 脚本功能: 货物兑换奖励（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：点击右键打开 / 有机会获得气海凝神丹、叶露凝金、任意一套99武学等丰厚奖励。
-- 分支（随机取一）：
--   随机取一 → 随机取一：气海凝神丹×1; 叶露凝金×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "Game_growitem_5", 1 }, { "growitem_8", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_wgyz_prize", item, target, RULE)
end
