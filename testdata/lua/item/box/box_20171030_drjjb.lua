-----------------------------------------
-- @ 脚本名称: item/box/box_20171030_drjjb.lua
-- @ 脚本功能: 签到嘉奖包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：装有丰厚道具的礼包 / 打开可获得混元易经丹*3，天山雪莲果*2，五蕴伏魔品礼包中的一种，在每日20点至22点之间打开则有机会获得古谱残卷包*1，打造台锦盒*1、玄玉粉*1。 / 需按当前服务器九阴志进程，实力达到：一内服务器需达到融会贯通，二内服务器需达到出类拔萃，三内及镇派服务器需达到傲视群雄，四内及六品装备服务器需达到无与伦比，五内及隐世门派服务器需达到举世无双，六内服务器需达到威震寰宇。且玩家是江湖名俊方可使用。 / 右击使用
-- 分支（随机取一）：
--   随机取一 → 随机取一：混元易筋丹×3; 天山雪莲果×2; 五蕴伏魔品礼包×1; 古谱残卷包×1; 【打造台】锦盒×1; 玄玉粉×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "faculty_event_02", 3 }, { "additem_0010", 2 }, { "box_20210708_wyfmp_fc_001", 1 }, { "box_kxhd_gpcjb_001", 1 }, { "box_hd_dzt", 1 }, { "equip_tihuan_601", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_20171030_drjjb", item, target, RULE)
end
