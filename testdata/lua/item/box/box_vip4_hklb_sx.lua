-----------------------------------------
-- @ 脚本名称: item/box/box_vip4_hklb_sx.lua
-- @ 脚本功能: vip4回馈礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击使用 / 精美的礼包，打开后可获得百晓生兵录（上等）*20、百年雪莲果*5、五蕴伏魔品*60、奇珍异宝*2、 大如意丸（绑定）*3、金元再生丹*3、VIP4尊享随机礼包*1
-- 分支（随机取一）：
--   随机取一 → 随机取一：百晓生兵录(上等)×20; 雪莲果×5; 五蕴伏魔品×60; 奇珍异宝×2; 大如意丸×3; 金元再生丹×3
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "binglu113", 20 }, { "additem_0011", 5 }, { "item_exchange_xm_mark", 60 }, { "box_fytxA_qzyb_madh", 2 }, { "may_lifeitem_3", 3 }, { "item_clone_damage0", 3 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_vip4_hklb_sx", item, target, RULE)
end
