-----------------------------------------
-- @ 脚本名称: item/box/box_xueyutaosha_fc_001.lua
-- @ 脚本功能: 雪域逃杀奖励包（一等）（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：为奖励雪域逃杀表现优异者特制的礼包 / 右击使用，打开按当前服务器九阴志进程可获得： / 一内阶段服务器：武道争锋令牌*40，有机会获得金丝粉、玄玉粉、优质融合散、精致融合散 / 二内阶段服务器：武道争锋令牌*44，有机会获得金丝粉、玄玉粉、优质融合散、精致融合散 / 三内及镇派阶段服务器：武道争锋令牌*48，有机会获得金丝粉、玄玉粉、优质融合散、精致融合散 / 四内及六品装备阶段服务器：武道争锋令牌*52，有机会获得金丝粉、玄玉粉、优质融合散、精致融合散 / 五内及隐世门派阶段服务器：武道争锋令牌*56，有机会获得金丝粉、玄玉粉、优质融合散、精致融合散 / 六内阶段服务器：武道争锋令牌*60
-- 分支（随机取一）：
--   随机取一 → 随机取一：金丝粉×1; 玄玉粉×1; 优质融合散×1; 精致融合散×1; 金丝粉×1; 玄玉粉×1; 优质融合散×1; 精致融合散×1; 金丝粉×1; 玄玉粉×1; 优质融合散×1; 精致融合散×1; 金丝粉×1; 玄玉粉×1; 优质融合散×1; 精致融合散×1; 金丝粉×1; 玄玉粉×1; 优质融合散×1; 精致融合散×1; 金丝粉×1; 玄玉粉×1; 优质融合散×1; 精致融合散×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "equip_tihuan_501", 1 }, { "equip_tihuan_601", 1 }, { "equip_newshop_501", 1 }, { "equip_newshop_601", 1 }, { "equip_tihuan_501", 1 }, { "equip_tihuan_601", 1 }, { "equip_newshop_501", 1 }, { "equip_newshop_601", 1 }, { "equip_tihuan_501", 1 }, { "equip_tihuan_601", 1 }, { "equip_newshop_501", 1 }, { "equip_newshop_601", 1 }, { "equip_tihuan_501", 1 }, { "equip_tihuan_601", 1 }, { "equip_newshop_501", 1 }, { "equip_newshop_601", 1 }, { "equip_tihuan_501", 1 }, { "equip_tihuan_601", 1 }, { "equip_newshop_501", 1 }, { "equip_newshop_601", 1 }, { "equip_tihuan_501", 1 }, { "equip_tihuan_601", 1 }, { "equip_newshop_501", 1 }, { "equip_newshop_601", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_xueyutaosha_fc_001", item, target, RULE)
end
