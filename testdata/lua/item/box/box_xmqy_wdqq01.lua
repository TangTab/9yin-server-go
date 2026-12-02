-----------------------------------------
-- @ 脚本名称: item/box/box_xmqy_wdqq01.lua
-- @ 脚本功能: “武动全球”礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 奖励丰厚的礼包，打开有机会获得YY至尊礼包或YY江湖礼包。
-- 分支（随机取一）：
--   随机取一 → 随机取一：YY至尊礼包×1; YY江湖礼包×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "box_yylb_zzlb01", 1 }, { "box_yylb_jhlb01", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_xmqy_wdqq01", item, target, RULE)
end
