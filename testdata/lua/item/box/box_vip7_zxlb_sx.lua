-----------------------------------------
-- @ 脚本名称: item/box/box_vip7_zxlb_sx.lua
-- @ 脚本功能: vip7尊享随机礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击使用 / 精美的礼包，打开后随机可获得百晓生兵录（上等）*30、百年雪莲果*6、五蕴伏魔品*60奖励中的任意一个。
-- 分支（随机取一）：
--   随机取一 → 随机取一：百晓生兵录(上等)×30; 雪莲果×6
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "binglu113", 30 }, { "additem_0011", 6 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_vip7_zxlb_sx", item, target, RULE)
end
