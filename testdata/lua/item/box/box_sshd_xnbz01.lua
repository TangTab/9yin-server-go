-----------------------------------------
-- @ 脚本名称: item/box/box_sshd_xnbz01.lua
-- @ 脚本功能: 喜庆礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 包装精致的红色礼包，看起来十分喜庆。打开可获得楼云礼盒或迎福礼盒，更有机会赢取大量楼云令奖励。
-- 分支（随机取一）：
--   随机取一 → 随机取一：楼云礼盒×1; 迎福礼盒×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "box_sshd_xnbz02", 1 }, { "box_sshd_xnbz03", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_sshd_xnbz01", item, target, RULE)
end
