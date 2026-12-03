// Package doll 翡翠娃娃（NewTreasure，ItemType 193）的属性行掷值。
//
// 数据在 share/rule/randomequiprule/（用户 2026-12-03「娃娃没生成属性」「娃娃：参考
// G:\pojie\ai\9yin-server-go-2433」；设计书 Q-E10 此前只立项没落码）：
//
//	newtersure/newtemplate.ini        [TemplateRandomID] base_rule=<节号>       → baseproprule 的节
//	newtersure/baseproprule.ini       [base_rule] r=<lo>,<hi>,<propstore 节号>    0..9999 掷点落区间取属性
//	newtersure/baseproplevel_<品质>.ini [propstore 节号] <Level>=<值>               按品质 / 等级查值
//	boxlevel.ini [NewTreasure]        r=<ColorLevel>,<x>,<条数>                   → 附加行条数（3..6 → 2/3/4/5）
//	newtersure/addproprule.ini        [Prop] r=<lo>,<hi>,<propstore 节号>          → 附加属性池
//	                                 [Color] r=<lo>,<hi>,<品质 1..4>              → 附加行品质池
//	newtersure/addproplevel_<品质>.ini [propstore 节号] <等级>=<lo>,<hi>            → 该品质 / 等级的值域
//	propstore.ini                     [节号] PropName=<面板属性名>
//
// 一件娃娃的 RandomPropRec（与宝物同一张 6 列记录：propstore 节号 / 值 / 锁 / 有效 / 品质 /
// 等级）：
//
//	行 0   基础属性行 [propID,value,0,0,0,0]——恰好一条，newtreasure_1_x_0N 对 base_rule
//	       0–5 区间随机取一种、newtreasure_grow_6_NN 对 6–18 单属性定死；flag=0 不显示
//	      （官方方言，capture-players timeline obj=1-30..33；flag=1 且品质 0 会让客户端拼出
//	       ui.newtreasure.quality_0 这种露键名的文案）；
//	行 1..N 附加属性行 [propID,value,0,1,品质,等级 1]——条数按 boxlevel[NewTreasure] 的
//	       ColorLevel，属性掷 [Prop]、品质掷 [Color]、值取 addproplevel_<品质> 等级 1 的
//	       区间内的整数；客户端娃娃表单只渲染 flag==1 的行、从第 1 行起循环。
//
// 参考仓 2433（cmd/protocol-probe/random_equip_gen.go rollWawa）同口径。任务娃娃
// （NeedRandom=4）的行写死在 newtreasuretask.ini，不走这里。淬炼 / 强化升级（688 子
// 14–22）没接。
package doll

import (
	"fmt"
	"math/rand"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// ItemTypeNewTreasure 娃娃的物品种类。
const ItemTypeNewTreasure = 193

// ruleDir 规则表目录（数据根下）。
const ruleDir = "share/rule/randomequiprule"

// AddLevel 附加行恒取的等级（新娃娃的附加属性都是 1 级；升级走淬炼玩法，未建）。
const AddLevel = 1

// Tables 娃娃规则表；单表缺席只降级（记 Missing），Roll 报不成立。
type Tables struct {
	Source  string
	Missing []string
	// templates 模板号（equipment.ini TemplateRandomID）→ base_rule 号。
	templates map[int]string
	// baseRules base_rule 号 → 区间行（表序）。
	baseRules map[string][]rollRange
	// baseLevels 品质 → propstore 节号 → 等级 → 值。
	baseLevels map[int]map[int32]map[int]float64
	// addRules addproprule：[Prop]（属性池）/ [Color]（品质池）→ 区间行。
	addRules map[string][]rollRange
	// addLevels 品质 → propstore 节号 → 等级 → [lo, hi]。
	addLevels map[int]map[int32]map[int][2]float64
	// addCounts boxlevel.ini [NewTreasure]：ColorLevel → 附加行条数。
	addCounts map[int]int
	// propNames propstore 节号 → PropName。
	propNames map[int32]string
}

// rollRange baseproprule / addproprule 的一行：掷点落在 [lo, hi] 取第三列（属性 / 品质号）。
type rollRange struct {
	lo, hi int
	value  int32
}

// IsDoll 这件是不是翡翠娃娃（ConfigID 前缀 / EquipType / ItemType 任一）。
func IsDoll(configID, equipType string, itemType int) bool {
	return strings.HasPrefix(strings.ToLower(configID), "newtreasure_") ||
		strings.EqualFold(equipType, "NewTreasure") || itemType == ItemTypeNewTreasure
}

// Load 从数据根装七张表。调用方保证 root 存在（装备目录胜出的那个根）。
func Load(root string) *Tables {
	t := &Tables{
		Source:     root,
		templates:  map[int]string{},
		baseRules:  map[string][]rollRange{},
		baseLevels: map[int]map[int32]map[int]float64{},
		addRules:   map[string][]rollRange{},
		addLevels:  map[int]map[int32]map[int][2]float64{},
		addCounts:  map[int]int{},
		propNames:  map[int32]string{},
	}
	t.load("newtersure/newtemplate.ini", func(section, key, value string) error {
		if key == "base_rule" {
			if id, err := strconv.Atoi(section); err == nil {
				t.templates[id] = strings.TrimSpace(value)
			}
		}
		return nil
	})
	t.load("newtersure/baseproprule.ini", t.readRollRanges(t.baseRules))
	// 品质表文件名带品质号（真实树 3..6）：逐个试 1..9，缺的不记 Missing（天然就没有）。
	for color := 1; color <= 9; color++ {
		levels := map[int32]map[int]float64{}
		t.loadQuiet(fmt.Sprintf("newtersure/baseproplevel_%d.ini", color), func(section, key, value string) error {
			store, err1 := strconv.Atoi(section)
			level, err2 := strconv.Atoi(key)
			val, err3 := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err1 != nil || err2 != nil || err3 != nil {
				return nil
			}
			if levels[int32(store)] == nil {
				levels[int32(store)] = map[int]float64{}
			}
			levels[int32(store)][level] = val
			return nil
		})
		if len(levels) > 0 {
			t.baseLevels[color] = levels
		}
	}
	// 附加行：boxlevel 条数、addproprule 两张池、addproplevel_<品质 1..4>（逐个试 1..9）。
	t.load("boxlevel.ini", func(section, key, value string) error {
		if section != "NewTreasure" || key != "r" {
			return nil
		}
		parts := strings.Split(value, ",")
		if len(parts) < 3 {
			return nil
		}
		color, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
		count, err2 := strconv.Atoi(strings.TrimSpace(parts[2]))
		if err1 != nil || err2 != nil {
			return nil
		}
		t.addCounts[color] = count
		return nil
	})
	t.load("newtersure/addproprule.ini", t.readRollRanges(t.addRules))
	for quality := 1; quality <= 9; quality++ {
		bands := map[int32]map[int][2]float64{}
		t.loadQuiet(fmt.Sprintf("newtersure/addproplevel_%d.ini", quality), func(section, key, value string) error {
			store, err1 := strconv.Atoi(section)
			level, err2 := strconv.Atoi(key)
			lo, hi, ok := parseBand(value)
			if err1 != nil || err2 != nil || !ok {
				return nil
			}
			if bands[int32(store)] == nil {
				bands[int32(store)] = map[int][2]float64{}
			}
			bands[int32(store)][level] = [2]float64{lo, hi}
			return nil
		})
		if len(bands) > 0 {
			t.addLevels[quality] = bands
		}
	}
	t.load("propstore.ini", func(section, key, value string) error {
		if key == "PropName" {
			if store, err := strconv.Atoi(section); err == nil {
				t.propNames[int32(store)] = strings.TrimSpace(value)
			}
		}
		return nil
	})
	sort.Strings(t.Missing)
	return t
}

// readRollRanges 「r=<lo>,<hi>,<号>」行的读法（baseproprule / addproprule 同形）。
func (t *Tables) readRollRanges(into map[string][]rollRange) func(section, key, value string) error {
	return func(section, key, value string) error {
		if key != "r" {
			return nil
		}
		parts := strings.Split(value, ",")
		if len(parts) < 3 {
			return nil
		}
		lo, loErr := strconv.Atoi(strings.TrimSpace(parts[0]))
		hi, hiErr := strconv.Atoi(strings.TrimSpace(parts[1]))
		v, vErr := strconv.Atoi(strings.TrimSpace(parts[2]))
		if loErr != nil || hiErr != nil || vErr != nil {
			return nil
		}
		into[section] = append(into[section], rollRange{lo: lo, hi: hi, value: int32(v)})
		return nil
	}
}

// parseBand 「<lo>,<hi>」值域。
func parseBand(value string) (lo, hi float64, ok bool) {
	parts := strings.SplitN(value, ",", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	lo, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	hi, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	return lo, hi, err1 == nil && err2 == nil && hi >= lo
}

// load 读 ruleDir 下的一张表；缺席记入 Missing。
func (t *Tables) load(rel string, cb func(section, key, value string) error) {
	if !t.loadQuiet(rel, cb) {
		t.Missing = append(t.Missing, rel)
	}
}

// loadQuiet 读一张表；文件缺席或解析失败返回 false。
func (t *Tables) loadQuiet(rel string, cb func(section, key, value string) error) bool {
	data, err := sharedata.ReadTextFile(filepath.Join(t.Source, filepath.FromSlash(ruleDir), filepath.FromSlash(rel)))
	if err != nil {
		return false
	}
	return fskit.ParseItems(data, cb) == nil
}

// PropName propstore 节号 → 面板属性名（MaxHPAdd…）。
func (t *Tables) PropName(store int32) (string, bool) {
	if t == nil {
		return "", false
	}
	name, ok := t.propNames[store]
	return name, ok && name != ""
}

// AddCount 这件娃娃（按品质）应带几条附加属性行；表缺席 / 品质没登记 0。
func (t *Tables) AddCount(colorLevel int) int {
	if t == nil {
		return 0
	}
	return t.addCounts[colorLevel]
}

// BandOf 附加行在该品质 / 等级下的值域（addproplevel_<品质>）。
func (t *Tables) BandOf(quality int32, id int32, level int) ([2]float64, bool) {
	if t == nil {
		return [2]float64{}, false
	}
	band, ok := t.addLevels[int(quality)][id][level]
	return band, ok
}

// roll 区间表掷点（0..9999）；没有行 / 掷点没落进任何区间 false。
func roll(ranges []rollRange) (rollRange, bool) {
	if len(ranges) == 0 {
		return rollRange{}, false
	}
	point := rand.Intn(10000)
	for _, r := range ranges {
		if point >= r.lo && point <= r.hi {
			return r, true
		}
	}
	return rollRange{}, false
}

// RollBase 掷一件娃娃的基础属性行：模板号 → base_rule → 掷点取属性 → 按品质 / 等级查值。
// 模板没登记、区间没覆盖掷点、该品质 / 等级没有值都返回 ok=false（调用方不烙）。
func (t *Tables) RollBase(templateID, colorLevel, level int) (rolestate.TreasureProp, bool) {
	if t == nil {
		return rolestate.TreasureProp{}, false
	}
	rule, ok := t.templates[templateID]
	if !ok {
		return rolestate.TreasureProp{}, false
	}
	picked, ok := roll(t.baseRules[rule])
	if !ok {
		return rolestate.TreasureProp{}, false
	}
	value, ok := t.baseLevels[colorLevel][picked.value][level]
	if !ok {
		return rolestate.TreasureProp{}, false
	}
	// 基础行 flag=0（不显示）；品质 / 等级列全 0。
	return rolestate.TreasureProp{ID: picked.value, Value: value}, true
}

// Roll 掷一件娃娃的全套属性行：基础行（行 0）＋按品质追加的附加行（flag=1，品质 / 等级 1）。
// 基础行掷不出返回 ok=false。附加行池表缺席只少行：属性没掷到即停，该品质 / 等级没有
// 值域的那条跳过。
func (t *Tables) Roll(templateID, colorLevel, level int) ([]rolestate.TreasureProp, bool) {
	base, ok := t.RollBase(templateID, colorLevel, level)
	if !ok {
		return nil, false
	}
	props := []rolestate.TreasureProp{base}
	props = append(props, t.RollAdds(colorLevel, t.AddCount(colorLevel))...)
	return props, true
}

// RollAdds 掷 count 条附加属性行（flag=1，品质 1..4，等级 AddLevel）。
func (t *Tables) RollAdds(colorLevel, count int) []rolestate.TreasureProp {
	var out []rolestate.TreasureProp
	if t == nil {
		return out
	}
	for i := 0; i < count; i++ {
		prop, ok := roll(t.addRules["Prop"])
		if !ok {
			break
		}
		quality := int32(1)
		if picked, ok := roll(t.addRules["Color"]); ok {
			quality = picked.value
		}
		band, ok := t.addLevels[int(quality)][prop.value][AddLevel]
		if !ok {
			continue
		}
		span := int(band[1]) - int(band[0]) + 1
		if span <= 0 {
			continue
		}
		out = append(out, rolestate.TreasureProp{
			ID: prop.value, Value: float64(int(band[0]) + rand.Intn(span)),
			Flag: 1, ReviseLevel: quality, RevisePower: AddLevel,
		})
	}
	return out
}

// IsAddRow 这一条是不是附加属性行（flag=1，客户端娃娃表单只渲染这种）。
func IsAddRow(prop rolestate.TreasureProp) bool { return prop.Flag == 1 }
