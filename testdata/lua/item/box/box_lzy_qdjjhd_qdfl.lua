-----------------------------------------
-- @ 脚本名称: item/box/box_lzy_qdjjhd_qdfl.lua
-- @ 脚本功能: 签到福礼（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：装有丰厚道具的礼包，打开可获得单日嘉奖包*1，签到嘉奖包*1 / 单日嘉奖包：打开可获得驱魔令*1，礼蛋锦盒*2（未开启三内九阴志的服务器获得天山雪莲果*1）。 / 签到嘉奖包：打开可获得混元易经丹*3，天山雪莲果*2，五蕴伏魔品礼包中的一种，在每日20点至22点之间打开则有机会获得古谱残卷包*1，打造台锦盒*1、玄玉粉*1。 / 右击使用
-- 分支（随机取一）：
--   随机取一 → 随机取一：混元易筋丹×3; 天山雪莲果×2; 五蕴伏魔品礼包×1; 古谱残卷包×1; 【打造台】锦盒×1; 玄玉粉×1
-- 各支都发：单日嘉奖包×1; 签到嘉奖包×1; 驱魔令×1; 【礼蛋】锦盒×2
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "box_20171010_ryfyb_guj_001", 1 }, { "box_20171030_drjjb", 1 }, { "item_xm_fjyc_01", 1 }, { "box_hd_zdld", 2 } },
    branches = {
        { when = "else",
          pick = { { "faculty_event_02", 3 }, { "additem_0010", 2 }, { "box_20210708_wyfmp_fc_001", 1 }, { "box_kxhd_gpcjb_001", 1 }, { "box_hd_dzt", 1 }, { "equip_tihuan_601", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_lzy_qdjjhd_qdfl", item, target, RULE)
end
