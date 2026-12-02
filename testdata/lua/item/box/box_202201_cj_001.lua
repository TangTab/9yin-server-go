-----------------------------------------
-- @ 脚本名称: item/box/box_202201_cj_001.lua
-- @ 脚本功能: 虎虎生威（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开后有几率获得“虎虎生威”碎片、稀世珍宝、修补工具、小体型丹药包、纯阳符剑、打造台兑换凭证、百晓生兵录、浣洗券 / 右键打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：稀世珍宝×1; 修补工具×1; 纯阳符剑×1; 打造台兑换凭证×1; 百晓生兵录×1; 浣洗券×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "box_power_redeem_fc", 1 }, { "fixitem_002", 1 }, { "item_exchange_xm_mark_01", 1 }, { "equip_duihuan_002", 1 }, { "binglu111", 1 }, { "recast_ticket_001", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_202201_cj_001", item, target, RULE)
end
