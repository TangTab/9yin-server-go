package npcfeed

// monster.go 怪物族摆放（attacknpc.xml 静态项 + attacknpc_creator.xml 刷新器）：
// 进目录前的展开，与怪物行上才有值的几个字段。
//
// 刷新器模型（客户端编辑器导出；全树 17,810 条静态项 / 36,932 个刷新器）：
//
//	<creator x y z radius WakeupRange ChaseRange PatrolRange [HateLink …]>
//	  <item id amount refreshtime [NotPositive …]>          组内一种怪
//	    <position x z ay [WeaponMode WeaponName BornAction …] />   已摆的点
//	  </item>
//	</creator>
//
// 已摆点逐点成实例（sharedata.ReadCreatorDir 展开，No=组:项:序）；没给
// position 的只留一行（Random=1、No=组:项、坐标即刷新器中心），由这里按
// amount 在 radius 圆内落点。
//
// 闸门（join.eligible）：EventNpc / TaskSubId（任务触发生成）/ SubSceneNo
// （活动态——怪物族里任意类都不常驻）不注册。

import (
	"fmt"
	"hash/fnv"
	"math"
	"math/rand"
	"strconv"
	"strings"
	"time"
)

// monsterFiles 怪物摆放档（白名单成员）。其余 *_creator 档是宝箱 / 采集 /
// 押镖 / 节日，各走各的玩法，不在这里收。
var monsterFiles = map[string]bool{
	"attacknpc.xml":         true,
	"attacknpc_creator.xml": true,
}

// IsMonsterFile 摆放类别是否怪物族。
func IsMonsterFile(file string) bool { return monsterFiles[file] }

// randomAmountMax 单条无摆点行展开上限（数据里 amount 最大 6）。
const randomAmountMax = 128

// refreshMax 刷新间隔上限（防脏值；数据里最大 3600000ms）。
const refreshMax = 24 * time.Hour

// expandRandomPlacement 无摆点的刷新器行 → amount 个实例（圆内均匀落点，y 取
// 刷新器的 y）。已摆点行（No=组:项:序）与静态项原样返回；amount=0 的行不出场。
// 任务触发（TaskSubId）/ 活动态（SubSceneNo）的刷新器整组不注册（eligible），
// 不必展开。
//
// 落点是确定性的：种子取刷新器 No + 项 No，同一行每次装载、两条数据来源
// （share 直读 / XML 产物）给出相同的坐标——来源对拍测试靠它。
func expandRandomPlacement(p Placement) []Placement {
	if p.Attrs["Random"] != "1" || strings.Count(p.Attrs["No"], ":") >= 2 {
		return []Placement{p}
	}
	if strings.TrimSpace(p.Attrs["TaskSubId"]) != "" || strings.TrimSpace(p.Attrs["SubSceneNo"]) != "" {
		return nil
	}
	amount := intOf(p.Attrs["amount"])
	if amount <= 0 {
		return nil
	}
	amount = min(amount, randomAmountMax)
	radius, _ := parseCoord(p.Attrs["radius"])
	if radius < 0 {
		radius = 0
	}
	_, itemNo, _ := strings.Cut(p.Attrs["No"], ":")
	rng := rand.New(rand.NewSource(int64(seedOf(p.Attrs["CreatorNo"] + ":" + itemNo))))
	ay, _ := parseCoord(p.Attrs["ay"])
	out := make([]Placement, 0, amount)
	for k := 1; k <= amount; k++ {
		attrs := make(map[string]string, len(p.Attrs))
		for name, value := range p.Attrs {
			attrs[name] = value
		}
		inst := p
		inst.Attrs = attrs
		inst.X, inst.Z, inst.AY = p.X, p.Z, ay
		if radius > 0 {
			// 圆内均匀：r = R√u，θ = 2πv。
			r := radius * math.Sqrt(rng.Float64())
			theta := 2 * math.Pi * rng.Float64()
			inst.X, inst.Z = p.X+r*math.Cos(theta), p.Z+r*math.Sin(theta)
		}
		if ay == 0 && amount > 1 {
			inst.AY = 2 * math.Pi * rng.Float64() // 同组多只没给朝向：散开
		}
		attrs["No"] = fmt.Sprintf("%s:%s:%d", p.Attrs["CreatorNo"], itemNo, k)
		attrs["x"], attrs["z"], attrs["ay"] = formatCoord(inst.X), formatCoord(inst.Z), formatCoord(inst.AY)
		out = append(out, inst)
	}
	return out
}

// applyMonster 怪物族行的字段：Monster 标记、摆放层视觉覆盖、刷新间隔、
// 警戒 / 追击范围、主动被动。
func applyMonster(spawn *Spawn, p Placement, tpl TemplateRow) {
	spawn.Monster = true
	spawn.Template = overlayPlacement(tpl.Attrs, p.Attrs)
	spawn.Refresh = refreshDelay(p.Attrs)
	spawn.Wake = metersOf(p.Attrs, "WakeupRange")
	spawn.Chase = metersOf(p.Attrs, "ChaseRange")
	spawn.Aggressive = aggressiveOf(p.Attrs, tpl.Attrs)
}

// placementOverlay 摆放层可覆盖模板层的视觉列：物化帧只读模板层，摆放点的
// 持握方式 / 武器不叠上去，怪就全按模板默认持握出场（已摆点里 2 万处带）。
// 空值不覆盖（creator 行不收空值属性，表达不了「清空」）。
var placementOverlay = []string{"WeaponName", "WeaponMode"}

// overlayPlacement 摆放层叠在模板层上（没有可覆盖的列就原样返回模板表，
// 不克隆）。
func overlayPlacement(template, placement map[string]string) map[string]string {
	patched, cloned := template, false
	for _, key := range placementOverlay {
		value := strings.TrimSpace(placement[key])
		if value == "" || value == template[key] {
			continue
		}
		if !cloned { // 首个要覆盖的列才克隆，不污染模板缓存
			patched, cloned = mergeRows(template, nil), true
		}
		patched[key] = value
	}
	return patched
}

// refreshDelay 摆放的刷新时间（静态项 RefreshTime / 刷新器项 refreshtime）→
// 死亡到重生的间隔；没给返回 0（用缺省）。数据里两种单位并存：<1000 按秒
// （"5"、"60"），≥1000 按毫秒（"30000"、"120000"）。
//
// 负值不当作「不重生」：-1 是副本 / 活动场景怪的常态值（51 个场景整档 -1），
// 实例未建模，先按缺省重生——否则这些怪打死一次就永久消失。
func refreshDelay(attrs map[string]string) time.Duration {
	raw := strings.TrimSpace(attrs["RefreshTime"])
	if raw == "" {
		raw = strings.TrimSpace(attrs["refreshtime"])
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	if value < 1000 {
		value *= 1000
	}
	d := time.Duration(value * float64(time.Millisecond))
	if d > refreshMax {
		d = refreshMax
	}
	return d
}

// metersOf 摆放行的范围列（米）；负值 / 非数 = 没给（0）。
func metersOf(attrs map[string]string, key string) float32 {
	value, err := parseCoord(attrs[key])
	if err != nil || value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	return float32(value)
}

// aggressiveOf 主动怪判据。NotPositive 列的极性以客户端脚本为准
// （old_form_main_select.lua：0 → 红名、1 → 黄名）：0 = 主动，玩家进警戒范围
// 即索敌；1 = 被动，被打才还手。空值按 0——全树摆放层给空值模板填值时
// 6488:351（静态项）/ 1640:2（刷新器项）填的是 0。摆放行自带的值优先（静态项
// 全带、刷新器项约 29% 带），其余看模板列；其它取值（全库仅一例 2）不认识，
// 按被动。
func aggressiveOf(placement, template map[string]string) bool {
	value := strings.TrimSpace(placement["NotPositive"])
	if value == "" {
		value = strings.TrimSpace(template["NotPositive"])
	}
	return value == "" || value == "0"
}

// AggroRadius 主动索敌半径（米）：主动怪的警戒范围；不主动 / 没给范围为 0。
func (s Spawn) AggroRadius() float64 {
	if !s.Monster || !s.Aggressive || s.Wake <= 0 {
		return 0
	}
	return float64(s.Wake)
}

// CorpseKeepDelay 尸体停留：模板 DestroyTime1（列注释「无拾取物消失时间」，
// 秒）；非怪物族 / 宝箱或没给返回 0（调用方用缺省）。
func (s Spawn) CorpseKeepDelay() time.Duration {
	if !s.Monster && !s.Chest {
		return 0
	}
	seconds, err := strconv.Atoi(strings.TrimSpace(s.Template["DestroyTime1"]))
	if err != nil || seconds <= 0 || seconds > 3600 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

// CorpseLootKeepDelay 带掉落物尸体停留：模板 DestroyTime2（列注释「最大消失时间」，
// 秒，钳 1..3600）；非怪物族 / 宝箱或没给返回 0（调用方回落缺省 60s）。
func (s Spawn) CorpseLootKeepDelay() time.Duration {
	if !s.Monster && !s.Chest {
		return 0
	}
	seconds, err := strconv.Atoi(strings.TrimSpace(s.Template["DestroyTime2"]))
	if err != nil || seconds <= 0 || seconds > 3600 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

func intOf(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}

func formatCoord(v float64) string {
	return strconv.FormatFloat(v, 'f', 3, 64)
}

func seedOf(key string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(key))
	return h.Sum64()
}
