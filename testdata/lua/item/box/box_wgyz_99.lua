-----------------------------------------
-- @ 脚本名称: item/box/box_wgyz_99.lua
-- @ 脚本功能: 99武学大礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：点击右键打开 / 内装有云霄飞剑/五郎八卦棍/神风诀/天罗舞/九宫剑法/鸳鸯双刀众多武学中的任意一套。武学宝盒为绑定，书页不绑定。
-- 分支（随机取一）：
--   随机取一 → 随机取一：五郎八卦棍×1; 九宫剑法×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "newdataosha_chengdu_037", 1 }, { "gujxjmj_CS_jh_jgjf", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_wgyz_99", item, target, RULE)
end
