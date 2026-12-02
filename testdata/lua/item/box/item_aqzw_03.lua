-----------------------------------------
-- @ 脚本名称: item/box/item_aqzw_03.lua
-- @ 脚本功能: “暗器之王”侠义盒(二内)（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / “暗器之王”活动专有奖励，打开有机会获得一阶打造台、江湖内功、进阶轻功秘籍、江湖武学、修为丹、暗器材料。
-- 分支（随机取一）：
--   随机取一 → 随机取一：一阶打造台×1; 封武领悟武学包（江湖武学）×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "box_guildwar_difen_dazaotai_limit", 1 }, { "box_huashan_rankaward02", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("item_aqzw_03", item, target, RULE)
end
