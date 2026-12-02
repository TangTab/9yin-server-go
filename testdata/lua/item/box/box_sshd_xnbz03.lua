-----------------------------------------
-- @ 脚本名称: item/box/box_sshd_xnbz03.lua
-- @ 脚本功能: 迎福礼盒（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 精致的红色礼盒，打开有机会获得中级修补工具，高级修补工具，气海凝神丹，百花清心丹，楼云任务令牌等珍贵道具。
-- 分支（随机取一）：
--   随机取一 → 随机取一：中级修补工具×1; 高级修补工具×1; 气海凝神丹×1; 百花清心丹×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "fixitem_003", 1 }, { "fixitem_004", 1 }, { "Game_growitem_5", 1 }, { "growitem_11", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_sshd_xnbz03", item, target, RULE)
end
