-----------------------------------------
-- @ 脚本名称: item/box/box_20170918_ryfyb_fc_004.lua
-- @ 脚本功能: 双节嘉奖包（四）（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：装有丰厚道具的礼包 / 右击使用 / 打开可获得混元易筋丹*3，天山雪莲果*2，五蕴伏魔品礼包中的一种，更有机会获得古谱残卷包*1，打造台锦盒*1、玄玉粉*1。 / 需拥有江湖名俊身份方可打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：混元易筋丹×3; 天山雪莲果×2; 五蕴伏魔品礼包×1; 古谱残卷包×1; 【打造台】锦盒×1; 玄玉粉×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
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
    return BoxRuntime.on_use("box_20170918_ryfyb_fc_004", item, target, RULE)
end
