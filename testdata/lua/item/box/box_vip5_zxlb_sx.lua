-----------------------------------------
-- @ 脚本名称: item/box/box_vip5_zxlb_sx.lua
-- @ 脚本功能: vip5尊享随机礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击使用 / 精美的礼包，打开后随机可获得百晓生兵录（上等）*10、百年雪莲果*2、五蕴伏魔品*20奖励中的任意一个。
-- 分支（随机取一）：
--   随机取一 → 随机取一：百晓生兵录(上等)×10; 雪莲果×2
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "binglu113", 10 }, { "additem_0011", 2 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_vip5_zxlb_sx", item, target, RULE)
end
