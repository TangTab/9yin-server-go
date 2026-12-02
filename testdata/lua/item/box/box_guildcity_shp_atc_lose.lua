-----------------------------------------
-- @ 脚本名称: item/box/box_guildcity_shp_atc_lose.lua
-- @ 脚本功能: 边城虎斗攻守战活跃奖励（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开后获得修为灌注10000，有几率获得以下道具：马哨【绝地】（8天），边城虎斗残卷礼包，武学礼盒1-3，玄玉粉（绑定），浣洗券（绑定）*3，宝物洗练券（绑定）*3，娃娃淬炼券（绑定）*3，15天武器风物志，永久武器风物志 / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：边城虎斗残卷礼包×1; 玄玉粉×1; 浣洗券×3
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "box_guildcity_shp_cj_001", 1 }, { "equip_tihuan_601", 1 }, { "recast_ticket_001", 3 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_guildcity_shp_atc_lose", item, target, RULE)
end
