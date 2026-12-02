-----------------------------------------
-- @ 脚本名称: item/box/box_202209_qy_001.lua
-- @ 脚本功能: 虎虎生威（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开后有几率获得武学宝盒、玄玉粉·碎片、打造台兑换凭证、龙纹拓石*5、纯阳符剑*10、玉蜂浆（一天）*2、小体型丹药包（一天）*2 / 右键打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：武学宝盒×1; 玄玉粉·碎片×1; 打造台兑换凭证×1; 龙纹拓石×5; 纯阳符剑×10; 玉蜂浆×2
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "box_daily_skill", 1 }, { "equip_tihuan_601_suipian", 1 }, { "equip_duihuan_002", 1 }, { "item_trad_xmp", 5 }, { "item_exchange_xm_mark_01", 10 }, { "item_gumu_zhouchang_007", 2 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_202209_qy_001", item, target, RULE)
end
