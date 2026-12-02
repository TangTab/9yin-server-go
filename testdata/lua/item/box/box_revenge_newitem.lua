-----------------------------------------
-- @ 脚本名称: item/box/box_revenge_newitem.lua
-- @ 脚本功能: 天梯道具奖励包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键使用打开 / 天梯道具奖励包，有机会随机获得疾风令、奔雷令、聚雨令、逐电令中的任意一个天梯道具。完成天梯日常任务有机会获得
-- 分支（随机取一）：
--   随机取一 → 随机取一：疾风令×1; 奔雷令×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "tianti_special_001", 1 }, { "tianti_special_002", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_revenge_newitem", item, target, RULE)
end
