-----------------------------------------
-- @ 脚本名称: item/box/box_jjgg_ysmp_001.lua
-- @ 脚本功能: 隐世门派银环玉符礼包（条件开包；tools/boxgen/boxgen.py 按描述还原生成，请勿手改）
-----------------------------------------
-- 描述：右键点击打开 / 右击使用，可随机获得琉璃符（西山古墓）、琉璃符（长风镖局）、琉璃符（念萝坝）、琉璃符（神水宫）、琉璃符（华山派）、琉璃符（望辉洲） / 宗派会意功第五页兑换开启后，有几率获得银曜环（西山古墓）、银曜环（长风镖局）、银曜环（念萝坝）、银曜环（神水宫）、银曜环（华山派）、银曜环（望辉洲） / 使用条件：需要江湖名俊
-- 分支（随机取一）：
--   随机取一 → 随机取一：琉璃符（西山古墓）×1; 琉璃符（长风镖局）×1; 琉璃符（念萝坝）×1; 琉璃符（神水宫）×1; 琉璃符（华山派）×1; 琉璃符（望辉洲）×1; 银曜环（西山古墓）×1; 银曜环（长风镖局）×1; 银曜环（念萝坝）×1; 银曜环（神水宫）×1; 银曜环（华山派）×1; 银曜环（望辉洲）×1
require("item/box/box_runtime")

local RULE = {
    on = "pick",
    branches = {
        { when = "else",
          pick = { { "item_yswj_gm", 1 }, { "item_yswj_cf", 1 }, { "item_yswj_nlb", 1 }, { "item_yswj_ssg", 1 }, { "item_yswj_hsp", 1 }, { "item_yswj_whz", 1 }, { "item_ysng_gm", 1 }, { "item_ysng_cf", 1 }, { "item_ysng_nlb", 1 }, { "item_ysng_ssg", 1 }, { "item_ysng_hsp", 1 }, { "item_ysng_whz", 1 } },
        },
    },
}

function can_use(item, target)
    return BoxRuntime.can_use(item, target, RULE)
end

function on_use(item, target)
    return BoxRuntime.on_use("box_jjgg_ysmp_001", item, target, RULE)
end
