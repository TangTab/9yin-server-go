-----------------------------------------
-- @ 脚本名称: item/box/box_wnhd_thlb01.lua
-- @ 脚本功能: 特惠礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 精致的礼包，打开有机会获得叶露凝金，行脚令，修补工具10个，直捣黄龙5个，更有机会获得”江南顽猴“礼盒。
-- 分支（随机取一）：
--   随机取一 → 随机取一：叶露凝金×1; 行脚令×1; 修补工具×10; 直捣黄龙×5
-- 各支都发：“江南顽猴”礼盒×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "box_wnhd_monkey01", 1 } },
    branches = {
        { when = "else",
          pick = { { "growitem_8", 1 }, { "backtown_tool", 1 }, { "fixitem_002", 10 }, { "item_wfqb01", 5 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_wnhd_thlb01", item, target, RULE)
end
