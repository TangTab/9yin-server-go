-----------------------------------------
-- @ 脚本名称: item/box/box_pld_jin002.lua
-- @ 脚本功能: 清音壁死忠奖励包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：获得清音壁死忠身份所得奖励，内含2万修为、1万修为灌注，有机会获得打造台锦盒、纯阳符剑。 / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：【打造台】锦盒×1; 纯阳符剑×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "box_hd_dzt", 1 }, { "item_exchange_xm_mark_01", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_pld_jin002", item, target, RULE)
end
