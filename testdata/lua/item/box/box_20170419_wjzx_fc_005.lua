-----------------------------------------
-- @ 脚本名称: item/box/box_20170419_wjzx_fc_005.lua
-- @ 脚本功能: 晚间在线礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：精致的礼包，打开后可获得混元易经丹*5、紫宸丹*1、五蕴伏魔品*5中的一个，更有机会获得武学宝盒、打造台锦盒、古谱残卷包、至尊风物志兑换凭证等奖励 。 / 需要实力达到“融会贯通”且有江湖名俊身份方可使用 / 右键点击打开
-- 分支（随机取一）：
--   随机取一 → 随机取一：武学宝盒×1; 【打造台】锦盒×1; 古谱残卷包×1
-- 各支都发：混元易筋丹×5; 紫宸丹×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "faculty_event_02", 5 }, { "zhenqi_activity_002", 1 } },
    branches = {
        { when = "else",
          pick = { { "box_daily_skill", 1 }, { "box_hd_dzt", 1 }, { "box_kxhd_gpcjb_001", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_20170419_wjzx_fc_005", item, target, RULE)
end
