-----------------------------------------
-- @ 脚本名称: item/box/box_prize_wywl_jqjj009.lua
-- @ 脚本功能: 结局九奖励包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 结局九奖励包，内含50000修为、30000修为灌注、50000真气、百晓生兵录*100，还有机会获得金丝粉、玄玉粉、江湖内功残卷、古谱残卷。 / 需江湖名俊方可打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：金丝粉×1; 玄玉粉×1
-- 各支都发：百晓生兵录×100
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "binglu111", 100 } },
    branches = {
        { when = "else",
          pick = { { "equip_tihuan_501", 1 }, { "equip_tihuan_601", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_prize_wywl_jqjj009", item, target, RULE)
end
