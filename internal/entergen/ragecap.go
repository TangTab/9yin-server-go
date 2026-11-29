package entergen

import (
	"strconv"
	"strings"
)

// 怒气上限（MaxSP）= 基础 50 + 当前【运行】内功的档位加成（用户 2026-11-29
// 定版，设计书 docs/combat/临时属性系统设计书.md §2.3 裁决 Q11）。分档权威 =
// docs/guides/neigong-beginner-guide.md §六：只看运行中的那一本，非叠加——
//
//	宗派内功  一内 +40、二内 +50、三内 +60、四内 +70、五内/六内/会意功 +80
//	隐世门派  一内 +60、二内 +70
//	势力      徐家庄 +40；金针沈家/万兽山庄 +60；天轮寺/青衣阁/移花宫/无根门/丁氏山庄 +70
//	江湖内功  坐忘功 +30；其它 +70
//
// 官服帧四档命中（取证文档 §7.3）：无内功 50、坐忘功 80、唐门一内 90、锦衣六内
// 130。与旧表（基数 80、一内 +10 … 五内 +50、坐忘功 +10）相比，只有无内功
//（80 → 50）与坐忘功（90 → 80）两档的总量变了。
//
// 书目分层（哪个 ConfigID 属哪一档）取自客户端 ini/ui/wuxue/neigong_type.ini
//（UI 索引，极少变动；资源升级需人工复核）：宗派段后缀 _001.._006 = 一内..
// 六内、_101 = 会意功；隐世段档位按段内【位置】而非后缀（ng_xd/ng_gm 段首位
// 是 _002）。指南势力表列「丁氏山庄」而 ini 无此段、恰多出桃花岛段，其余 7 家
// 名字逐一吻合，故桃花岛按该 +70 槽位处理。指南未覆盖的段与未知 ConfigID
// 返回 0——分档无依据时不虚构加成。
//
// 线上口径：官方全程零下发 MaxSPAdd(583)，加成在服务端折进 MaxSP(580) 一次
// 给出；客户端怒气球分母 = MaxSP + MaxSPAdd（form_sp_bar.lua），583 不出帧时
// 按默认 0 参与，分母与本服上限一致。登录 0x0D 里的 MaxSP=100 是占位，真值由
// 0x10 推；运行内功变化时官服重推 MaxSP。

// baseMaxSP 怒气上限的基础位：无内功 / 书目无分档依据时的上限（官服新号帧值）。
const baseMaxSP int32 = 50

// maxRageCapAdd 内功能给的最大档位加成（五内/六内/会意功封顶）。
const maxRageCapAdd int32 = 80

// RageCap 本次进场的怒气上限：基础位 + 运行内功的档位加成。运行内功 = 人物
// 数据大批按其下发层级 / 实力的那本（vitalBook）。与当前怒气无关——那是会话
// 值，走 Context.SP。
func RageCap(ctx Context) int32 {
	return baseMaxSP + neiGongRageCapAdd(vitalBook(ctx).ConfigID)
}

// schoolNeiGongPrefixes 宗派段（neigong_type.ini）的门派前缀；后缀 _001.._006
// = 一内..六内、_101 = 会意功。
var schoolNeiGongPrefixes = map[string]bool{
	"sl": true, "wd": true, "em": true, "gb": true, "tm": true,
	"jl": true, "jy": true, "jz": true, "mj": true, "ts": true,
	"kl": true, "xt": true, "wxp": true,
}

// hiddenForceRageCapAdd 隐世门派各段书目（档位按段内位置冻结，注意
// ng_xd/ng_gm 段一内是 _002）。
var hiddenForceRageCapAdd = map[string]int32{
	// 一内 +60（ng_xd/ng_gm 段首位是 _002，次位 _001 即二内 +70）
	"ng_xd_001": 70, "ng_xd_002": 60,
	"ng_gm_001": 70, "ng_gm_002": 60,
	"ng_cf_001": 60, "ng_cf_002": 70,
	"ng_nl_001": 60, "ng_nl_002": 70,
	"ng_ssg_001": 60, "ng_ssg_002": 70,
	"ng_hs_001": 60, "ng_hs_002": 70,
	"ng_wx_001": 60, "ng_wx_002": 70,
	"ng_dm_001": 60, "ng_dm_002": 70,
	"ng_sjy_001": 60, "ng_sjy_002": 70,
	"ng_xmg_001": 60, "ng_xmg_002": 70,
	"ng_tyhg_001": 60, "ng_tyhg_002": 70,
	"ng_whz_001": 60, "ng_whz_002": 70,
	"ng_bg_001": 60, "ng_bg_002": 70,
}

// forceRageCapAdd 势力内功（各一本，固定值；桃花岛 = 指南「丁氏山庄」+70
// 槽位，见文件头注）。
var forceRageCapAdd = map[string]int32{
	"ng_xj_001": 40, // 徐家庄
	"ng_sj_001": 60, // 金针沈家
	"ng_ws_001": 60, // 万兽山庄
	"ng_tl_001": 70, // 天轮寺
	"ng_qy_001": 70, // 青衣阁
	"ng_yh_001": 70, // 移花宫（明玉神功）
	"ng_wg_001": 70, // 无根门
	"ng_th_001": 70, // 桃花岛（碧波心经）
}

// zuoWangGongID 坐忘功：江湖内功里的最低档（官服帧 MaxSP=80 = 50 + 30）。
const zuoWangGongID = "ng_jh_001"

// zuoWangGongRageCapAdd 坐忘功的档位加成。
const zuoWangGongRageCapAdd int32 = 30

// jianghuRageCapAdd 江湖内功的默认档（其它）。
const jianghuRageCapAdd int32 = 70

// schoolRageCapAdd 宗派内功第 tier 内（1..6）的档位加成：一内 40 起每内 +10，
// 封顶 maxRageCapAdd。
func schoolRageCapAdd(tier int32) int32 {
	return min(30+tier*10, maxRageCapAdd)
}

// neiGongRageCapAdd 运行该内功时的怒气上限加成（0 = 无依据，不加成）。
// configID 为 neigong.ini QName（如 ng_wd_001）。
func neiGongRageCapAdd(configID string) int32 {
	if configID == "" {
		return 0
	}
	if add, ok := forceRageCapAdd[configID]; ok {
		return add
	}
	if add, ok := hiddenForceRageCapAdd[configID]; ok {
		return add
	}
	parts := strings.Split(configID, "_")
	school, suffix := "", ""
	if len(parts) == 3 && parts[0] == "ng" {
		school, suffix = parts[1], parts[2]
	}
	// 江湖段：ng_jh_*（坐忘功 +30，其余 +70）与两段式的九阴/九阳神功、造化功。
	if school == "jh" || configID == "ng_jyzj" || configID == "ng_jysg" || configID == "ng_task_001" {
		if configID == zuoWangGongID {
			return zuoWangGongRageCapAdd
		}
		return jianghuRageCapAdd
	}
	if !schoolNeiGongPrefixes[school] {
		return 0
	}
	switch suffix {
	case "001", "002", "003", "004", "005", "006":
		tier, err := strconv.Atoi(suffix)
		if err != nil {
			return 0
		}
		return schoolRageCapAdd(int32(tier)) // 一内 40 .. 六内 80（封顶）
	case "101": // 会意功
		return maxRageCapAdd
	}
	return 0
}
