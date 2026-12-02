-----------------------------------------
-- @ 脚本名称: item/box/box_shp_2024122_002.lua
-- @ 脚本功能: 江湖名俊惊喜包(1天）（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开后可以获得雪莲丹*5，有概率获得门派荣誉凭证，打造台兑换凭证礼包，奇珍兑换券，开光材料礼包，【时装】锦盒，浣洗券，【体型丹药】包裹，纯阳符剑，开光材料兑换券（三品），玄玉粉，精致融合散·六品， 武学书页，古谱残卷等。 / 需江湖名俊，且只能在21点10分-23点30分之间方可打开。 / 打开后请尽快取走里面的道具。 / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：打造台兑换凭证礼包×1; 奇珍兑换券×1; 开光材料礼包×1; 【时装】锦盒×1; 浣洗券×1; 【体型丹药】包裹×1; 纯阳符剑×1; 开光材料兑换券（三品）×1; 玄玉粉×1; 精致融合散·六品×1
-- 各支都发：雪莲丹×5
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "additem_0020", 5 } },
    branches = {
        { when = "else",
          pick = { { "box_20200427_shp_003", 1 }, { "qizhen_duihuanquan", 1 }, { "box_jindi_award_005", 1 }, { "box_hd_sz", 1 }, { "recast_ticket_001", 1 }, { "box_hwcymrhd_fc_001", 1 }, { "item_exchange_xm_mark_01", 1 }, { "item_kaiguan_duihuan_001", 1 }, { "equip_tihuan_601", 1 }, { "equip_newshop_601_replace_6level", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_shp_2024122_002", item, target, RULE)
end
