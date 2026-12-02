-----------------------------------------
-- @ 脚本名称: item/box/box_sdhd_004.lua
-- @ 脚本功能: 金兰礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击打开 / 仗剑同行活动给的礼袋,内含百年雪莲果*5，有机会开出金丝粉*1、玄玉粉*1。
-- 分支（随机取一）：
--   随机取一 → 随机取一：金丝粉×1; 玄玉粉×1
-- 各支都发：雪莲果×5
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "additem_0011", 5 } },
    branches = {
        { when = "else",
          pick = { { "equip_tihuan_501", 1 }, { "equip_tihuan_601", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_sdhd_004", item, target, RULE)
end
