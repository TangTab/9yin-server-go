// Package jingmaidata 经脉静态目录（服务端只读，直读客户端 share 树）。
//
// 经脉域的表与引用链（2026-11-29 客户端树核对；参考端 2433
// cmd/protocol-probe/jingmai_progress.go·jingmai_attrs.go 的目录面，按本
// 客户端的数据规则重建）：
//
//	share/skill/jingmai/jingmai.ini            [jm_*] 经脉：Name / StaticData / ItemType=1003
//	share/skill/jingmai/jingmai_static.ini     [StaticData] Min/MaxVarPropNo——数据上限＝区间宽
//	                                          （正经 216、跷脉 225、其余 180）
//	share/skill/jingmai/jingmai_varprop.ini    [VarPropNo] Level + @PropModifyPackRec（逐层属性包）＋ BufferID / BufferLevel / BufferCondition（经脉 buff 位，416 档带）
//	share/modifypack/proppack.ini              属性包行（modifypack 装载）
//	share/faculty/wuxuelevelinfo.ini           [jm_*] r=<层>,<升下一层所需真气>,<速度 真气/分>,<过关条件>
//	share/skill/xuewei/xuewei.ini              [xw_*] 穴位：Name / StaticData / ItemType=1004
//	share/skill/xuewei/xuewei_static.ini       [StaticData] Min/MaxVarPropNo——穴位档号（View44 行的 VarPropNo 列）
//	share/skill/xuewei/xuewei_activerule.ini   [内功ID] r=<层>;<穴位ID>——内功修到该层自动开穴
//	share/skill/jingmai/wuji.ini               [xuewei_wuji] 穴位 → 冲开奖励的武技点（159 穴合计 252）
//	share/skill/jingmai/jingmai_convert.ini    [Convert] 正脉 ↔ 逆脉
//	share/skill/jingmai/jingmai_active_exclude.ini [exclude] 激活互斥
//	share/item/tool_item.ini                   script=Tonic 的奇珍（珍宝）道具行；script=XueWeiItem
//	                                          的穴位道具行（灵枢遗策 / 穴位-N：开穴 / 升融汇重，xueweiitem.go）
//	share/skill/jingmai/tonic_step.ini         [档] 该档各属性的值
//	share/skill/jingmai/tonic_suiyin_max_info.ini  碎银档：[经脉] r=<条件>,<最大档>,<珍宝>
//	share/skill/jingmai/tonic_yinzi_max_info.ini   银子档：同上
//	share/skill/jingmai/zhenqi.ini             power_zhenqi（实力等级→每日真气配额）等系数
//	share/rule/condition.ini                   基础条件
//	share/rule/condition_formula.ini           条件公式（& 与、| 或、括号）
//
// 档号 VarPropNo = 100000 + 经脉号×1000 + 等级（全 35 脉 7,326 档成立），是官服
// View45 行的 VarPropNo 列同一个值。逐层属性包是该等级的总量，不按层累加。
//
// 条件求值只覆盖经脉域用得到的基础条件（穴位 / 内功 / 经脉容器的等级、玩家
// 属性比较、珍宝记录值）；其余类型按「不满足」处理并计入 Stats，不猜语义。
package jingmaidata

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fivedim"
	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// Catalog 经脉静态目录（进程级只读）。
type Catalog struct {
	// MerID 按经脉 ConfigID 取经脉。
	meridians map[string]*Meridian
	// byStatic 经脉号 StaticData → 经脉。
	byStatic map[int32]*Meridian
	// order jingmai.ini 的节序。
	order []string
	// Levels 经脉档目录（VarPropNo → 该层属性包的行；fivedim.Catalog）。
	Levels *fivedim.Catalog
	// acupoints 穴位 ID → 定义。
	acupoints map[string]*Acupoint
	// openRules 内功 ConfigID → 开穴规则（层升序）。
	openRules map[string][]OpenRule
	// tonics 奇珍道具 ConfigID → 定义。
	tonics map[string]*Tonic
	// tonicOrder 奇珍道具的节序（tool_item.ini）。
	tonicOrder []string
	// tonicSteps 档 → 各属性值。
	tonicSteps map[int32]map[string]float64
	// tonicCaps 价位 → 经脉 → 上限行（同珍宝可多行）。
	tonicCaps map[string]map[string][]TonicCap
	// xueWeiItems 穴位道具 ConfigID → 定义；xueWeiItemOrder 节序（tool_item.ini）。
	xueWeiItems     map[string]*XueWeiItem
	xueWeiItemOrder []string
	// condBase 闭环内的基础条件。
	condBase map[string]*condRow
	// condTree 闭环内（含公式）条件的求值树。
	condTree map[string]*condNode
	// itemConditions 经脉域道具（激活丹、真气丹族、穴位道具）的使用条件——并入条件闭包。
	itemConditions []string
	// formulas 经脉 → 层 → 属性 → 特殊属性公式（跷脉 / 隐脉 45 层起）。
	formulas map[string]map[int32]map[string]*Formula
	// hasFormulas 公式表是否装到（damage_calculate / formula.ini 缺席 false）。
	hasFormulas bool
	// zhenQi 真气系数与配额表。
	zhenQi ZhenQi
	// Source 数据根。
	Source string
	// Stats 装载统计。
	Stats Stats
}

// Stats 装载统计（trace / 测试用）。
type Stats struct {
	Meridians int
	XueWei    int
	OpenRules int
	VarProps  int
	Levels    int
	Gates     int
	Tonics    int
	TonicCaps int
	// XueWeiItems 收进的穴位道具件数（真实数据 264：240 普通开穴件 + 阳维六穴各
	// 4 篇——第 1 篇开穴、2–4 篇升重）。
	XueWeiItems int
	Conditions  int
	// Formulas 经脉公式行数（经脉 × 层 × 属性）。
	Formulas     int
	MissingPacks int
	// WuJiPointRows / WuJiPointTotal wuji.ini [xuewei_wuji] 收进的穴位条数与武技点
	// 合计（真实数据 159 条 / 252）。
	WuJiPointRows  int
	WuJiPointTotal int32
	// Unsupported 闭环内无法求值的基础条件 ID（样本，最多 16 个）。
	Unsupported []string
	// UnsupportedCount 无法求值的基础条件个数。
	UnsupportedCount int
	// UnsupportedByType 无法求值的原因计数（"type 19" 等 / "missing" / "formula"）。
	UnsupportedByType map[string]int
	// Missing 缺席的非核心表（降级运行）。
	Missing []string
}

// readSections 读一份 share 树下的 ini 并按节成组（官方 CIniFile 方言）。
func readSections(root string, rel ...string) ([]fskit.Section, error) {
	path := filepath.Join(append([]string{root, "share"}, rel...)...)
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		return nil, err
	}
	return fskit.ParseSections(data), nil
}

// readItems 读一份 share 树下的 ini 并逐条目回调。
func readItems(root string, rel []string, cb func(section, key, value string) error) error {
	path := filepath.Join(append([]string{root, "share"}, rel...)...)
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		return err
	}
	return fskit.ParseItems(data, cb)
}

// sectionGet 节内首个同名键的值。
func sectionGet(s fskit.Section, key string) (string, bool) {
	for i, k := range s.Keys {
		if k == key {
			return s.Values[i], true
		}
	}
	return "", false
}

// sectionAll 节内同名键的全部值（文件序）。
func sectionAll(s fskit.Section, key string) []string {
	var out []string
	for i, k := range s.Keys {
		if k == key {
			out = append(out, s.Values[i])
		}
	}
	return out
}

func atoi32(s string) (int32, bool) {
	v, err := strconv.ParseInt(strings.TrimSpace(s), 10, 32)
	if err != nil {
		return 0, false
	}
	return int32(v), true
}

func atof(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// Load 从数据根装载经脉目录。jingmai.ini / jingmai_static.ini 缺席返回
// 错误（没有经脉目录）；其余表缺席降级并记入 Stats.Missing。
func Load(root string) (*Catalog, error) {
	c := &Catalog{
		meridians: map[string]*Meridian{}, byStatic: map[int32]*Meridian{},
		acupoints: map[string]*Acupoint{}, openRules: map[string][]OpenRule{},
		tonics: map[string]*Tonic{}, tonicSteps: map[int32]map[string]float64{},
		tonicCaps:   map[string]map[string][]TonicCap{},
		xueWeiItems: map[string]*XueWeiItem{},
		condBase:    map[string]*condRow{}, condTree: map[string]*condNode{},
		Source: root,
	}
	if err := c.loadMeridians(root); err != nil {
		return nil, err
	}
	c.loadLevels(root)
	c.loadLevelsRows(root)
	c.loadAcupoints(root)
	c.loadTonics(root)
	c.loadConditions(root)
	c.loadFormulas(root)
	c.loadZhenQi(root)
	return c, nil
}

// Count 收录的经脉条数。
func (c *Catalog) Count() int {
	if c == nil {
		return 0
	}
	return len(c.order)
}

// Meridian 按 ConfigID 取经脉。
func (c *Catalog) Meridian(id string) (*Meridian, bool) {
	if c == nil {
		return nil, false
	}
	m, ok := c.meridians[id]
	return m, ok
}

// MeridianByStaticData 按经脉号（jingmai_static.ini 的节名）取经脉。
func (c *Catalog) MeridianByStaticData(staticData int32) (*Meridian, bool) {
	if c == nil {
		return nil, false
	}
	m, ok := c.byStatic[staticData]
	return m, ok
}

// EachMeridian 按 jingmai.ini 节序遍历经脉；visit 返回 false 中止。
func (c *Catalog) EachMeridian(visit func(*Meridian) bool) {
	if c == nil {
		return
	}
	for _, id := range c.order {
		if !visit(c.meridians[id]) {
			return
		}
	}
}

func (c *Catalog) missing(rel string) {
	c.Stats.Missing = append(c.Stats.Missing, rel)
}
