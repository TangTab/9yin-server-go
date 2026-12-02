-----------------------------------------
-- @ 脚本名称: item/box/box_guildwar3_domain_di.lua
-- @ 脚本功能: 帮会战驻地收益-地渊级（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：帮会驻地奖励 / 沉甸甸的宝箱，放有什么宝物呢？根据九阴志的不同将有极大概率获得绝地马哨、玄玉粉、禁地内功残卷、古谱残卷、打造台。
-- 分支（随机取一）：
--   随机取一 → 随机取一：玄玉粉×1; 禁地内功残卷×1; 感恩礼袋打造台奖励（打造台）×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "equip_tihuan_601", 1 }, { "item_ngw_ngcj_tips", 1 }, { "ganenlidai_box_007", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_guildwar3_domain_di", item, target, RULE)
end
