-----------------------------------------
-- @ 脚本名称: item/box/box_2017_dwhd_dwjsbx_004.lua
-- @ 脚本功能: 端午祭祀奖励宝箱（四）（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右击打开 / 完成端午祭祀活动获得的礼包，需江湖名俊方可打开；打开后可获得精致月凝内修丹*1；也可获得混元易筋丹*5，天山雪莲果*1，四内奖励包其中的一种，（四内奖励包各大宗派打开后可获得对应门派镇派高阶兑换道具*30，羊皮残片*10，无门派打开可获得羊皮残片*30，隐世势力打开可获得对应门派兑换道具*100。）；更有机会获得打造台锦盒*1（绑定，打开后可获得非绑定的打造台）
-- 分支（随机取一）：
--   随机取一 → 随机取一：混元易筋丹×5; 天山雪莲果×1; 四内奖励包×1
-- 各支都发：精致月凝内修丹×1; 【打造台】锦盒×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "item_lzy_cbt_yddy001", 1 }, { "box_hd_dzt", 1 } },
    branches = {
        { when = "else",
          pick = { { "faculty_event_02", 5 }, { "additem_0010", 1 }, { "box_2017_dwhd_4nei_001", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_2017_dwhd_dwjsbx_004", item, target, RULE)
end
