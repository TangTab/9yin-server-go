-----------------------------------------
-- @ 脚本名称: item/box/box_shp_20250109_003.lua
-- @ 脚本功能: 新春礼盒（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开后可以获得雪莲丹*1，有概率获得玉蜂浆（1天），【体型丹药】包裹，门派荣誉凭证，匿迹潜踪（1天），高级修补工具，侠恶道兑换令，魔髓丹（1天），奇珍兑换券礼包，打造台兑换凭证礼包，碎金，玄玉粉·碎片礼包。 / 在21点10分-23点30分之间打开有概率获得“新春头彩”。 / 需江湖名俊方可打开 / 打开后请尽快取走里面的道具。 / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：玉蜂浆×1; 【体型丹药】包裹×1; 匿迹潜踪（1天）×1; 高级修补工具×1; 侠恶道兑换令×1; 魔髓丹×1; 奇珍兑换券礼包×1; 打造台兑换凭证礼包×1; 碎金×1; 玄玉粉·碎片礼包×1
-- 各支都发：雪莲丹×1; 新春头彩×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "additem_0020", 1 }, { "box_shp_20250109_004", 1 } },
    branches = {
        { when = "else",
          pick = { { "item_gumu_zhouchang_007", 1 }, { "box_hwcymrhd_fc_001", 1 }, { "kill_worldrule_003_1d", 1 }, { "fixitem_004", 1 }, { "item_mind_guanjian_001", 1 }, { "item_xm_cost04_huodong_10new", 1 }, { "box_jinwu_qzdhq_cj_001", 1 }, { "box_20200427_shp_003", 1 }, { "cosh_fb_kq002", 1 }, { "box_lzy_qxqd_2xyfsp", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_shp_20250109_003", item, target, RULE)
end
