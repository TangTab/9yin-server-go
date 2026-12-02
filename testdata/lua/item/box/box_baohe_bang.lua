-----------------------------------------
-- @ 脚本名称: item/box/box_baohe_bang.lua
-- @ 脚本功能: 绑定宝盒（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 打开绑定宝盒，有机会获得1个被劫货物，1个被劫凭证，1个炫丽烟火。
-- 分支（随机取一）：
--   随机取一 → 随机取一：被劫货物×1; 炫丽烟火×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "item_hd_wgyz_01", 1 }, { "Acti_Firework_001", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_baohe_bang", item, target, RULE)
end
