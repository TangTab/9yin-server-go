-----------------------------------------
-- @ 脚本名称: item/box/box_vip7_hklb_sx.lua
-- @ 脚本功能: vip7回馈礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击使用，九阴志三内开启后方可使用 / 精美的礼包，打开后可获得百晓生兵录（上等）*45、百年雪莲果*10、五蕴伏魔品*120、奇珍异宝*4、 大如意丸（绑定）*5、金元再生丹*10、银锤*10、金锤*10、玉锤*10、改名文书*1、VIP7专属称号“至尊豪侠”、VIP7尊享随机礼包*1
-- 分支（随机取一）：
--   随机取一 → 随机取一：百晓生兵录(上等)×45; 雪莲果×10; 五蕴伏魔品×120; 奇珍异宝×4; 大如意丸×5; 金元再生丹×10; 银锤×10; 金锤×10; 玉锤×10; 改名文书×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "binglu113", 45 }, { "additem_0011", 10 }, { "item_exchange_xm_mark", 120 }, { "box_fytxA_qzyb_madh", 4 }, { "may_lifeitem_3", 5 }, { "item_clone_damage0", 10 }, { "item_zd_yinchui", 10 }, { "item_zd_jinchui", 10 }, { "item_zd_yuchui", 10 }, { "item_revise_7name", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_vip7_hklb_sx", item, target, RULE)
end
