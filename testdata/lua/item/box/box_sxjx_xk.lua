-----------------------------------------
-- @ 脚本名称: item/box/box_sxjx_xk.lua
-- @ 脚本功能: 盛夏绝学礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：点击右键打开 / 有机会获得傲世双绝礼包、炎阳刀法、清国清城掌、心佛掌、神风诀、墨子剑法、五郎八卦棍、伏月刺诀
-- 分支（随机取一）：
--   随机取一 → 随机取一：傲世双绝礼包×1; 清国清城掌×1; 心佛掌×1; 墨子剑法×1; 五郎八卦棍×1; 伏月刺诀×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "box_assj_xk", 1 }, { "shishe0004", 1 }, { "newdataosha_chengdu_036", 1 }, { "gujxjmj_CS_jh_mzjf", 1 }, { "newdataosha_chengdu_037", 1 }, { "gujxjmj_CS_jh_plbz", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_sxjx_xk", item, target, RULE)
end
