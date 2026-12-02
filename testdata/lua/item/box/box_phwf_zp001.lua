-----------------------------------------
-- @ 脚本名称: item/box/box_phwf_zp001.lua
-- @ 脚本功能: 武道争锋幸运礼盒（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：装有丰厚道具的礼包 / 打开可获得五蕴伏魔品*2，宝物盒，混元易筋丹，紫宸丹，雪莲果，同时有机会获得打造台，时装礼盒，五蕴宝盒，装备洗练礼包，宝物洗练礼包，娃娃淬炼礼包，金丝粉，玄玉粉 / 右击使用
-- 分支（随机取一）：
--   随机取一 → 随机取一：感恩礼袋打造台奖励（打造台）×1; 时装礼盒（7天）×1; 五蕴宝盒×1; 金丝粉×1; 玄玉粉×1
-- 各支都发：五蕴伏魔品×2; 宝物盒×1; 混元易筋丹×1; 紫宸丹×1; 雪莲果×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "item_exchange_xm_mark", 2 }, { "box_lzy_cbt_reword_putongbaowu", 1 }, { "faculty_event_02", 1 }, { "zhenqi_activity_002", 1 }, { "additem_0011", 1 } },
    branches = {
        { when = "else",
          pick = { { "ganenlidai_box_007", 1 }, { "box_20170404_szlh_fc_001", 1 }, { "box_jlqz_duihuan_01", 1 }, { "equip_tihuan_501", 1 }, { "equip_tihuan_601", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_phwf_zp001", item, target, RULE)
end
