-----------------------------------------
-- @ 脚本名称: item/box/box_hd_wyhd_07.lua
-- @ 脚本功能: 练武劳模惊喜礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 在活动大使尚武处使用练武劳模奖章兑换的精美礼包。打开将有机会获得百晓生兵录（上等）（绑定）*50，五蕴伏魔品包（绑定）打开获得五蕴伏魔品（绑定）*200，更有机会获得武学宝盒（绑定）*3，（打开书页不绑定），裁缝打造台锦盒（非绑定）*1（打开将有可能获得一个一阶或者二阶绑定的裁缝打造台），铁匠打造台锦盒（非绑定）*1（打开将有可能获得一个一阶或者二阶绑定的铁匠打造台），巧匠打造台锦盒（非绑定）*1（打开将有可能获得一个一阶或者二阶绑定的巧匠打造台），江湖内功残卷包（绑定）*1，（打开将有可能获得一张江湖内功残卷不绑定），至尊风物志兑换凭证（非绑定）*1等丰厚奖励。
-- 分支（随机取一）：
--   随机取一 → 随机取一：武学宝盒×3; 江湖内功残卷包×1
-- 各支都发：百晓生兵录(上等)×50; 五蕴伏魔品×200
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "binglu113", 50 }, { "item_exchange_xm_mark", 200 } },
    branches = {
        { when = "else",
          pick = { { "box_daily_skill", 3 }, { "box_2017_gpjxb_002", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_hd_wyhd_07", item, target, RULE)
end
