-----------------------------------------
-- @ 脚本名称: item/box/box_card_218.lua
-- @ 脚本功能: 春季新发型小礼花（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开可获得对应性别的无限次使用绑定换装图纸1张。 / 男角色可获得任意“朝云冲天冠”“飞云发带”“嵌宝玉发冠”“束发金冠”中的1个；女角色可获得任意“累丝金凤发饰”“望仙九鬟发饰”“鎏金穿花戏珠发饰”“银镀镶花发饰”中的1个。 / 春季新发型小礼花
-- 分支（按性别）：
--   男性角色 → 朝云冲天冠×1
--   女性角色 → 累丝金凤发饰×1
require("item/box/box_runtime")

local RULE = {
    on = "sex",
    branches = {
        { when = { prop = "Sex", eq = 1 },
          grants = { { "Tab_b_head_161_b", 1 } },
        },
        { when = { prop = "Sex", eq = 0 },
          grants = { { "Tab_g_head_161_b", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_card_218", item, target, RULE)
end
