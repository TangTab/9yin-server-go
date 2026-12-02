-----------------------------------------
-- @ 脚本名称: item/box/box_vip4_zxlb_sx.lua
-- @ 脚本功能: vip4尊享随机礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击使用 / 精美的礼包，打开后随机可获得百晓生兵录（上等）*5、百年雪莲果*1、五蕴伏魔品*10奖励中的任意一个。
-- 分支（随机取一）：
--   随机取一 → 随机取一：百晓生兵录(上等)×5; 雪莲果×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "binglu113", 5 }, { "additem_0011", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_vip4_zxlb_sx", item, target, RULE)
end
