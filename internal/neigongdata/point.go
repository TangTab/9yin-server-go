// point.go 内功点数面（江湖实力称号轴 PhaseNeiGongLevel ＋ 跷脉/隐脉威力的
// 分阵营点数 YinLevel/YangLevel/TaijiLevel）。
//
// 单门点数＝varprop[MinVarPropNo+Level-1].NeiGongLevel（docs/combat/内功点数
// 计算.md；引擎 GetNgPowerForShm 定式，曲线是逐行数据表、各档斜率不同）。
//
//	PhaseNeiGongLevel（内功等级）＝Σ 已学内功单门点数 —— 官方单倍口径，
//	    江湖内功不翻倍（逐门显示值＝GetNgPowerForShm 返回值）。
//	分阵营点数（经脉公式 [1218]/[1219] 的 YinLevel/YangLevel/TaijiLevel）
//	    ＝Σ 单门点数，按内功自身 nWuXing 归阵（5 太极 / 6 阴柔 / 7 阳刚），
//	    江湖内功按开关翻倍。聚合算法在官服服务端，客户端数据只给了公式与
//	    系数（share/skill/formula.ini [1218][1219]＋damage_calculate 44 行）。
package neigongdata

import "strings"

// WuXing 码（wuxuebaseinfo.ini nWuXing）。
const (
	WuXingTaiji    int32 = 5
	WuXingYinRou   int32 = 6
	WuXingYangGang int32 = 7
)

// JianghuDouble 江湖内功分阵营点数的翻倍范围（PhaseNeiGongLevel 不受影响）。
type JianghuDouble int32

const (
	// JianghuDoubleNone 江湖内功不翻倍。
	JianghuDoubleNone JianghuDouble = iota
	// JianghuDoubleMajor 只有十大江湖内功＋葵花宝典翻倍（社区口径）：
	// 混元功/无妄神功/残阳功诀/五行心法/紫霞功/毒蟾功/逆天邪功/冰心诀/
	// 血刀经/心斋秘篆＋葵花宝典。
	JianghuDoubleMajor
	// JianghuDoubleAll 全部 ng_jh_ 族内功翻倍（数据标签口径），但**剔除坐忘功**
	// （ng_jh_001）：官服时间线坐忘功 L1 → YinLevel=1、L2 → 2，是单倍计入的。
	// 其余含十大江湖＋葵花＋吸星、八荒、若水/醉仙/寒宵，以及先天功、北冥神功
	// 等。真实数据里该族 43 门只有 16 门带 BelongType=ng_jh，故按 QName 族名判。
	JianghuDoubleAll
)

// jianghuMajorConfigIDs 十大江湖内功＋葵花宝典（neigong.ini QName）。
var jianghuMajorConfigIDs = map[string]bool{
	"ng_jh_108": true, // 混元功
	"ng_jh_201": true, // 无妄神功
	"ng_jh_202": true, // 残阳功诀
	"ng_jh_203": true, // 五行心法
	"ng_jh_204": true, // 紫霞功
	"ng_jh_205": true, // 毒蟾功
	"ng_jh_208": true, // 逆天邪功
	"ng_jh_209": true, // 冰心诀
	"ng_jh_307": true, // 血刀经
	"ng_jh_214": true, // 心斋秘篆
	"ng_jh_507": true, // 葵花宝典
}

// Points 玩家已学内功的点数聚合。
type Points struct {
	// Total 内功等级（PhaseNeiGongLevel）：Σ 单门点数，单倍。
	Total int32
	// Yin / Yang / Taiji 分阵营点数（经脉公式 YinLevel/YangLevel/TaijiLevel）：
	// 按内功 nWuXing 归阵，江湖内功按开关翻倍。
	Yin   int32
	Yang  int32
	Taiji int32
	// Unattributed 阵营未知（nWuXing 缺）的内功点数，不进任何一阵。
	Unattributed int32
	// Doubled 翻倍生效的内功条数（trace 用）。
	Doubled int
}

// Learned 一门已学内功的点数输入（调用方从存档取）。
type Learned struct {
	ConfigID string
	// StaticData neigong_static 节号；0 时按 ConfigID 查目录。
	StaticData int32
	// Level 当前层。
	Level int32
}

// jingMaiOpenPrefix 经脉开通心法的 QName 前缀（真表 19 门：ng_jm_01 阴跷脉开通心法、
// ng_jm_05 足少阴肾经.逆开通心法…，各 1 层、每门记 1 点）。
const jingMaiOpenPrefix = "ng_jm_"

// IsJingMaiOpenBook 这门书是不是经脉开通心法：开经脉用的道具书，与内功书挂在同一张
// 学习包表上、用了会学进内功行集，但不算内功——内功点数一概不计（计算器目录
// Books、聚合 AggregatePoints、gm ngpoint；2026-12-07 用户裁决「这个不内功」）。
func IsJingMaiOpenBook(configID string) bool {
	return strings.HasPrefix(strings.TrimSpace(configID), jingMaiOpenPrefix)
}

// PointOf 单门内功 level 层的点数：钳进该书的档区间——level 超过数据满层
// 按满层计（旧档/GM 给的超额等级不丢点）；书不在目录或整档缺失 ok=false。
func (c *Catalog) PointOf(staticData, level int32) (int32, bool) {
	if c == nil {
		return 0, false
	}
	entry, ok := c.ranges[staticData]
	if !ok || entry.min <= 0 || entry.max < entry.min {
		return 0, false
	}
	if level < 1 {
		level = 1
	}
	if level > entry.max-entry.min+1 {
		level = entry.max - entry.min + 1
	}
	row := entry.min + level - 1
	point, ok := c.varProps[row]
	return point.NeiGongLevel, ok
}

// campOf 书的阴阳太极：优先 wuxuebaseinfo nWuXing，缺则由 BelongType
// 推（ng_mp_tj 太极 / ng_mp_yr 阴柔 / ng_mp_yg 阳刚）。未知 0。
func (c *Catalog) campOf(configID string, staticData int32) int32 {
	if w := c.wuXing[configID]; w == WuXingTaiji || w == WuXingYinRou || w == WuXingYangGang {
		return w
	}
	switch c.belong[staticData] {
	case "ng_mp_tj":
		return WuXingTaiji
	case "ng_mp_yr":
		return WuXingYinRou
	case "ng_mp_yg":
		return WuXingYangGang
	}
	return 0
}

// IsJianghuDouble 这门内功在给定开关下是否翻倍（gm 显示用）。
func (c *Catalog) IsJianghuDouble(mode JianghuDouble, configID string, staticData int32) bool {
	return c != nil && c.isJianghu(mode, configID, staticData)
}

// isJianghu 这门内功是否算江湖内功（按开关的口径）。
func (c *Catalog) isJianghu(mode JianghuDouble, configID string, staticData int32) bool {
	switch mode {
	case JianghuDoubleMajor:
		return jianghuMajorConfigIDs[configID]
	case JianghuDoubleAll:
		// 真实数据里 ng_jh 族 43 门只有 16 门带 BelongType=ng_jh（其余为空），
		// 「全部」按 QName 族名判定才完整；坐忘功单倍（官服实证）。
		if configID == "ng_jh_001" {
			return false
		}
		return strings.HasPrefix(configID, "ng_jh_") || c.belong[staticData] == "ng_jh"
	}
	return false
}

// AggregatePoints 聚合已学内功的点数。同一门重复出现（存档异常）只计一次；
// 经脉开通心法（IsJingMaiOpenBook）不算内功、不计。
func (c *Catalog) AggregatePoints(books []Learned, mode JianghuDouble) Points {
	var p Points
	if c == nil {
		return p
	}
	seen := map[string]bool{}
	for i := range books {
		b := &books[i]
		id := strings.TrimSpace(b.ConfigID)
		if id == "" || seen[id] || IsJingMaiOpenBook(id) {
			continue
		}
		seen[id] = true
		static := b.StaticData
		if static == 0 {
			if meta, ok := c.books[id]; ok {
				static = meta.StaticData
			}
		}
		point, ok := c.PointOf(static, b.Level)
		if !ok {
			continue
		}
		p.Total += point
		if c.isJianghu(mode, id, static) {
			point *= 2
			p.Doubled++
		}
		switch c.campOf(id, static) {
		case WuXingYinRou:
			p.Yin += point
		case WuXingYangGang:
			p.Yang += point
		case WuXingTaiji:
			p.Taiji += point
		default:
			p.Unattributed += point
		}
	}
	return p
}

// ParseJianghuDouble 环境变量/配置串转开关：none|off|0 / major|part|1（缺省）/
// all|2；无法识别按 major。
func ParseJianghuDouble(s string) JianghuDouble {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "all", "2", "true":
		return JianghuDoubleAll
	case "none", "off", "0", "false":
		return JianghuDoubleNone
	}
	return JianghuDoubleMajor
}

func (m JianghuDouble) String() string {
	switch m {
	case JianghuDoubleNone:
		return "none"
	case JianghuDoubleAll:
		return "all"
	}
	return "major"
}
