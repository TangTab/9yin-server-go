-----------------------------------------
-- @ 脚本名称: item/box/box_2202_qy_001.lua
-- @ 脚本功能: 虎虎生威（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开后有几率获得活跃度积分券【50点】、闯荡券、授业自习丹、神髓丹、侠恶道兑换令、翡翠娃娃淬炼券（1天）*10、打造台兑换凭证、奇珍兑换券（7天）*5、匿迹潜踪（1天）、玉蜂浆（1天）*2 / 右键打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：活跃度积分券【50点】×1; 闯荡券×1; 奖励包（授业自习丹）×1; 侠恶道兑换令×1; 翡翠娃娃淬炼券×10; 打造台兑换凭证×1; 奇珍兑换券×5; 匿迹潜踪（1天）×1; 玉蜂浆×2
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "item_dayactivityvalue50_fc", 1 }, { "item_tiguanguj_001", 1 }, { "box_20240919_dmfs_fc_001", 1 }, { "item_mind_guanjian_001", 1 }, { "newtreasure_grave", 10 }, { "equip_duihuan_002", 1 }, { "qizhen_duihuanquan", 5 }, { "kill_worldrule_003_1d", 1 }, { "item_gumu_zhouchang_007", 2 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_2202_qy_001", item, target, RULE)
end
