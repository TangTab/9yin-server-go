-----------------------------------------
-- @ 脚本名称: item/box/box_zybyhg_hwq003.lua
-- @ 脚本功能: 宫中巾帼奖励包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：非移花宫弟子礼包可开出5万演武丹，30到70个五蕴伏魔品，有机会开出逆天邪功残卷，无妄神功残卷，紫瑞心经残卷，五行心法残卷，残阳功残卷，以及一阶打造台，二阶打造台。 / 移花宫弟子礼包可开出25万移花宫武学演武丹，有机会开出逆天邪功残卷，无妄神功残卷，紫瑞心经残卷，五行心法残卷，残阳功残卷，以及一阶打造台。 / 右击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：【逆天邪功】残卷×1; 无妄神功残卷×1; 紫瑞心经残卷×1; 五行心法残卷×1; 一阶打造台×1; 二阶打造台×1; 【逆天邪功】残卷×1; 无妄神功残卷×1; 紫瑞心经残卷×1; 五行心法残卷×1; 一阶打造台×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "ng_cjbook_jh_208", 1 }, { "9ygc_huodong_070", 1 }, { "9ygc_huodong_075", 1 }, { "9ygc_huodong_085", 1 }, { "box_guildwar_difen_dazaotai_limit", 1 }, { "item_ngw_ejtz_tips", 1 }, { "ng_cjbook_jh_208", 1 }, { "9ygc_huodong_070", 1 }, { "9ygc_huodong_075", 1 }, { "9ygc_huodong_085", 1 }, { "box_guildwar_difen_dazaotai_limit", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_zybyhg_hwq003", item, target, RULE)
end
