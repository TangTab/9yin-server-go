-----------------------------------------
-- @ 脚本名称: item/box/box_2301_qy_001.lua
-- @ 脚本功能: 虎虎生威（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开后有几率获得羽毛、蟠桃、武学宝盒、纯阳符剑*10、傲仙玥*10、龙纹拓石*5、闯荡券、侠恶道兑换令、打造台兑换凭证、匿迹潜踪（1天） / 右键打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：羽毛×1; 蟠桃×1; 武学宝盒×1; 纯阳符剑×10; 傲仙玥×10; 龙纹拓石×5; 闯荡券×1; 侠恶道兑换令×1; 打造台兑换凭证×1; 匿迹潜踪（1天）×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "Item_cwqy_featrer", 1 }, { "Item_cwqy_taozi", 1 }, { "box_daily_skill", 1 }, { "item_exchange_xm_mark_01", 10 }, { "item_dwtdh_axy_fc", 10 }, { "item_trad_xmp", 5 }, { "item_tiguanguj_001", 1 }, { "item_mind_guanjian_001", 1 }, { "equip_duihuan_002", 1 }, { "kill_worldrule_003_1d", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_2301_qy_001", item, target, RULE)
end
