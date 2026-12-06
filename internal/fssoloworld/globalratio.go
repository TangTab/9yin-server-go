package fssoloworld

// globalratio.go 全服倍率（进程级热值，千分比 1000＝1 倍）：缺省取各自 env，
// gm ratio 热设全服即时生效、不落盘，重启回 env。与演武倍率（gm actratio，
// facultyact.go）同一套存法与取值范围（0.001..1000）。
//
//	act       演武收益倍率     每张卡收益与等额修为消耗 ×r（费用不变）——就是
//	                           gm actratio 改的那个值，两个命令读写同一处
//	livepoint 历练转化速度倍率 每 100s 一步的转化量 ×r（修为 / 潜能按比例同放大）
//	faculty   内修转化倍率     内修每分钟进修度的量 ×r（修为等额扣；升级拍余量
//	                           仍按官服口径丢弃）
//	zhenqi    真气获取倍率     经脉修炼每秒累积的真气 ×r（今日配额不放大；GM
//	                           jingmai zhenqi 直给的点数不放大）
//	respawn   怪物重生间隔倍率 怪死亡到重生的间隔 ×r（摆放 RefreshTime 与缺省
//	                           15s 同乘；尸体停留不变，monster.go）

import (
	"fmt"
	"net"
	"os"
	"strings"
	"sync/atomic"
)

type ratioSpec struct {
	key   string
	label string
	env   string
	note  string
	value *atomic.Int32
}

var (
	livepointRatio atomic.Int32
	facultyRatio   atomic.Int32
	zhenqiRatio    atomic.Int32
	respawnRatio   atomic.Int32
	dropRatio      atomic.Int32
)

var ratioSpecs = []*ratioSpec{
	{key: "act", label: "演武收益倍率", env: actRatioEnv, note: "每张卡收益与等额修为消耗，费用不变", value: &actFacultyRatio},
	{key: "livepoint", label: "历练转化速度倍率", env: "NINEYIN_LIVEPOINT_RATIO", note: "每 100s 一步的历练转化量（修为 / 潜能同比例）", value: &livepointRatio},
	{key: "faculty", label: "内修转化倍率", env: "NINEYIN_FACULTY_RATIO", note: "内修每分钟进度（修为等额消耗）", value: &facultyRatio},
	{key: "zhenqi", label: "真气获取倍率", env: "NINEYIN_ZHENQI_RATIO", note: "经脉修炼真气累积速度（今日配额不变）", value: &zhenqiRatio},
	{key: "respawn", label: "怪物重生间隔倍率", env: "NINEYIN_RESPAWN_RATIO", note: "怪死亡到重生的间隔（尸体停留不变）", value: &respawnRatio},
	{key: "drop", label: "怪物掉落倍率", env: "NINEYIN_DROP_RATIO", note: "缩放兜底与数据表掉落概率（1=标准，对之后死亡的怪生效）", value: &dropRatio},
}

func init() {
	for _, sp := range ratioSpecs {
		if sp.key == "act" {
			continue // 演武倍率的 env 装载在 facultyact.go 的 init 里（同一处值，不重复读）
		}
		sp.value.Store(parseActRatio(os.Getenv(sp.env), actRatioDefault))
	}
}

func ratioOf(key string) *ratioSpec {
	for _, sp := range ratioSpecs {
		if sp.key == key {
			return sp
		}
	}
	return nil
}

func (sp *ratioSpec) envDefault() int32 {
	return parseActRatio(os.Getenv(sp.env), actRatioDefault)
}

// ratioScale base × 倍率（千分比整数运算，四舍五入；base ≤ 0 原样）。各结算点
// 算出「倍率 1 时的量」后统一过这里，官服口径留在调用处一眼可见。base > 0 时
// 结果保底 1：倍率取到 0.001 这种极小值若截成 0，下游会把它当成「修为耗尽」
// （内修 facultyStop 停修落档；历练转化量为 0 却照样推帧落库），与 facultyGainOf
// 同口径。
func ratioScale(base int64, v *atomic.Int32) int64 {
	if base <= 0 {
		return base
	}
	n := (base*int64(v.Load()) + 500) / 1000
	if n < 1 {
		n = 1
	}
	return n
}

// gmRatioCommand gm ratio [key [倍率|reset]]：读 / 设全服倍率。无目标玩家
// （分流在 gmCommand 的目标解析之前，同 items）。无 key = 列全部，每项一行
// `key=倍率 名称 env=名:缺省 说明`（面板「全局参数」页按行解析）。
func (e *EchoConsole) gmRatioCommand(nc net.Conn, fields []string) {
	const usage = ">usage: gm ratio [key [倍率 0.001-1000 | reset]]（key: act livepoint faculty zhenqi respawn drop）\r"
	if len(fields) == 1 {
		fmt.Fprintf(nc, ">gm ratio: %d 项（全服热值，重启回 env）\r", len(ratioSpecs))
		for _, sp := range ratioSpecs {
			fmt.Fprintf(nc, ">%s=%s %s env=%s:%s %s\r", sp.key, formatActRatio(sp.value.Load()), sp.label, sp.env, formatActRatio(sp.envDefault()), sp.note)
		}
	} else if sp := ratioOf(fields[1]); sp == nil || len(fields) > 3 { // 多余参数不静默忽略
		fmt.Fprint(nc, usage)
	} else if len(fields) == 2 {
		fmt.Fprintf(nc, ">gm ratio %s: %s=%s（env %s=%s；%s）\r", sp.key, sp.label,
			formatActRatio(sp.value.Load()), sp.env, formatActRatio(sp.envDefault()), sp.note)
	} else if fields[2] == "reset" {
		sp.value.Store(sp.envDefault())
		fmt.Fprintf(nc, ">gm ratio %s: %s=%s\r", sp.key, sp.label, formatActRatio(sp.value.Load()))
	} else if permille, ok := parseActRatioStrict(fields[2]); !ok {
		fmt.Fprint(nc, usage)
	} else {
		sp.value.Store(permille)
		fmt.Fprintf(nc, ">gm ratio %s: %s=%s\r", sp.key, sp.label, formatActRatio(sp.value.Load()))
	}
	if len(fields) > 2 {
		e.srv.trace("gm ratio: %s", strings.Join(fields[1:], " "))
	}
	fmt.Fprint(nc, ">end\r")
}
