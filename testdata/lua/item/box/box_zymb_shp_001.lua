-----------------------------------------
-- @ 脚本名称: item/box/box_zymb_shp_001.lua
-- @ 脚本功能: 中原秘宝1（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：打开后可获得易筋丹*1，雪莲果*1，紫宸丹*1，有额外几率获得上等兵录包（小） ，江南顽猴，打造台锦盒，玄玉粉，古谱残卷包 / 右键点击使用
-- 分支（随机取一）：
--   随机取一 → 随机取一：上等兵录包（小）×1; 江南顽猴×1; 【打造台】锦盒×1; 玄玉粉×1; 古谱残卷包×1
-- 各支都发：易筋丹×1; 雪莲果×1; 紫宸丹×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    base = { { "CurFillValue_item_001_fc", 1 }, { "additem_0011", 1 }, { "zhenqi_activity_002", 1 } },
    branches = {
        { when = "else",
          pick = { { "box_sdblb_fc_01", 1 }, { "pet_hou_1", 1 }, { "box_hd_dzt", 1 }, { "equip_tihuan_601", 1 }, { "box_kxhd_gpcjb_001", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_zymb_shp_001", item, target, RULE)
end
