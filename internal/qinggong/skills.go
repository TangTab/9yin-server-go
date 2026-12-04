package qinggong

// skills.go QGSkill 技能三层联查（View46 轻功容器行的数据源）：
//
//	qgskill.ini       [技能 ConfigID] script=QGSkill StaticData ItemType Name QName QTypeID
//	qgskillstatic.ini [StaticData]   MinVarPropNo / MaxVarPropNo / QingGongName / QingGongType
//	qgskillprop.ini   [VarPropNo]    Level / Consumedec / UpgradeExp / @PropModifyPackRec…
//	wuxuelevelinfo.ini [技能 ConfigID] r=层,修为（可选：逐层升级修为的权威来源）
//	wuxuebaseinfo.ini  [技能 ConfigID] nQuality / nWuXing（可选：官服 View46 行的 Quality / WuXing 列）
//
// VarPropNo = MinVarPropNo + Level - 1（客户端 tips 表按它定位 qgskillprop.ini
// 的段，缺它轻功卡两组效果行全空）。

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// HighFlightType 大轻功本体的轻功系统类型（qgskillstatic QingGongType＝21：
// 百鸟凌云 / 蝶恋花 / 捉云履月…）。只有这一类有「激活」——官服
// ActiveQGSkillRec 末行 col1＝21，客户端引擎按 [col1=21] 取当前生效的大轻功。
// 同属 qinggong_gaojie 类别的 20（秘策·云行九霄）是被动：学会即生效，不占激活位。
const HighFlightType = 21

// SkillLevel 一层。
type SkillLevel struct {
	Level          int32
	NextUpgradeExp int32 // 升到下一层的修为（0＝没给 / 满层）
	// 该层的 Consumedec（qgskillprop 行；官服 View46 被动行的 Consumedec 列，
	// 层 5 的四个江湖被动是 2 / 7 / 9 / 5。大轻功各层没有这一行 → 0）。
	ConsumeDec int32
	// 该层 qgskillprop.ini 段里的三个修改包引用（重复行都保留——客户端每个
	// 包渲染一行效果说明）。
	Prop  []string
	Skill []string
	Buff  []string
}

// Skill 一个轻功技能（QGSkill 逻辑类）。
type Skill struct {
	ID           string
	Name         string
	ItemType     int32
	QTypeID      int32
	StaticData   int32
	MinVarPropNo int32
	MaxVarPropNo int32
	Level        int32 // 初始层
	MaxLevel     int32 // 静态表最大层（MaxVarPropNo - MinVarPropNo + 1 的层号）
	Levels       []SkillLevel
	QingGongName string // 所属类别（qinggong_N / qinggong_gaojie）
	QingGongType int32  // 轻功系统类型（大轻功 21、秘策 20；官服 ActiveQGSkillRec col1）
	Quality      int32  // wuxuebaseinfo nQuality（官服 View46 行 Quality 列，byte；缺 0）
	WuXing       int32  // wuxuebaseinfo nWuXing（官服 View46 行 WuXing 列；缺 0）
}

// IsHighFlight 是大轻功本体（QingGongType 21——可激活、占 ActiveQGSkillRec 激活位的那一类）。
func (s Skill) IsHighFlight() bool { return s.QingGongType == HighFlightType }

// LevelOf 存档层的权威化：没记过层（0）或越界时取目录初始层。
func (s Skill) LevelOf(saved int32) int32 {
	if saved < s.Level || saved > s.MaxLevel {
		return s.Level
	}
	return saved
}

// VarPropNoAt 该层在 qgskillprop.ini 里的段号。
func (s Skill) VarPropNoAt(level int32) int32 {
	if s.MinVarPropNo <= 0 {
		return 0
	}
	if level < s.Level {
		level = s.Level
	}
	return s.MinVarPropNo + level - 1
}

// UpgradeExpAt 该层的升级修为（没这一层的行给初始层的值）。
func (s Skill) UpgradeExpAt(level int32) int32 {
	for _, entry := range s.Levels {
		if entry.Level == level {
			return entry.NextUpgradeExp
		}
	}
	if len(s.Levels) > 0 {
		return s.Levels[0].NextUpgradeExp
	}
	return 0
}

// ModifyPacksAt 该层的修改包引用（没有这一层取不低于它的最低层）。
func (s Skill) ModifyPacksAt(level int32) SkillLevel {
	if len(s.Levels) == 0 {
		return SkillLevel{}
	}
	best := s.Levels[0]
	for _, entry := range s.Levels {
		if entry.Level == level {
			return entry
		}
		if entry.Level <= level {
			best = entry
		}
	}
	return best
}

// SkillCatalog 轻功技能目录（order＝客户端索引表页序；索引表缺席时是文件序）。
type SkillCatalog struct {
	byID  map[string]Skill
	order []string
}

// kv 一节里的一个条目（保留重复键）。
type kv struct{ key, value string }

// parseSections 官方方言解析 → 节序 + 每节的条目序（重复键逐条保留）。
func parseSections(data []byte) ([]string, map[string][]kv, error) {
	var order []string
	sections := map[string][]kv{}
	err := fskit.ParseItems(data, func(section, key, value string) error {
		if _, seen := sections[section]; !seen {
			order = append(order, section)
		}
		sections[section] = append(sections[section], kv{strings.TrimSpace(key), strings.TrimSpace(value)})
		return nil
	})
	return order, sections, err
}

// lastValue 节里某个键的值（重复键取最后一个；缺席空串）。
func lastValue(items []kv, key string) string {
	out := ""
	for _, item := range items {
		if strings.EqualFold(item.key, key) {
			out = item.value
		}
	}
	return out
}

// LoadSkills 读三层表（wuxuelevelinfo.ini 在场时一并读）。
func LoadSkills(root string) (*SkillCatalog, error) {
	skillOrder, skills, err := readSections(filepath.Join(root, "share", "skill", "qinggong", "qgskill.ini"))
	if err != nil {
		return nil, fmt.Errorf("qinggong: qgskill.ini: %w", err)
	}
	_, statics, err := readSections(filepath.Join(root, "share", "skill", "qinggong", "qgskillstatic.ini"))
	if err != nil {
		return nil, fmt.Errorf("qinggong: qgskillstatic.ini: %w", err)
	}
	_, props, err := readSections(filepath.Join(root, "share", "skill", "qinggong", "qgskillprop.ini"))
	if err != nil {
		return nil, fmt.Errorf("qinggong: qgskillprop.ini: %w", err)
	}
	// 逐层升级修为（可缺席）：节名＝技能 ConfigID（不分大小写），r=层,修为。
	levelExp := map[string]map[int32]int32{}
	if data, err := sharedata.ReadTextFile(filepath.Join(root, "share", "faculty", "wuxuelevelinfo.ini")); err == nil {
		_, levels, err := parseSections(data)
		if err != nil {
			return nil, fmt.Errorf("qinggong: wuxuelevelinfo.ini: %w", err)
		}
		for id, items := range levels {
			for _, item := range items {
				if !strings.EqualFold(item.key, "r") {
					continue
				}
				parts := strings.Split(item.value, ",")
				if len(parts) < 2 {
					continue
				}
				level, errLevel := strconv.Atoi(parts[0])
				exp, errExp := strconv.Atoi(parts[1])
				if errLevel != nil || errExp != nil || level <= 0 || exp < 0 {
					continue
				}
				key := strings.ToLower(strings.TrimSpace(id))
				if levelExp[key] == nil {
					levelExp[key] = map[int32]int32{}
				}
				levelExp[key][int32(level)] = int32(exp)
			}
		}
	}

	// wuxuebaseinfo 的品阶 / 五行（可缺席）：节名＝技能 ConfigID（官服 View46 被动行
	// 的 Quality / WuXing 列；大轻功本体在该表没有节 → 两列零省）。
	quality, wuXing := loadBaseInfo(root)

	c := &SkillCatalog{byID: map[string]Skill{}}
	for _, id := range skillOrder {
		fields := skills[id]
		if !strings.EqualFold(lastValue(fields, "script"), "QGSkill") {
			continue
		}
		staticData, errData := strconv.Atoi(lastValue(fields, "StaticData"))
		if errData != nil || staticData <= 0 {
			continue
		}
		staticFields, ok := statics[strconv.Itoa(staticData)]
		if !ok {
			continue
		}
		minVar, errMin := strconv.Atoi(lastValue(staticFields, "MinVarPropNo"))
		maxVar, errMax := strconv.Atoi(lastValue(staticFields, "MaxVarPropNo"))
		if errMin != nil || errMax != nil || minVar <= 0 || maxVar < minVar {
			continue
		}
		itemType, _ := strconv.Atoi(lastValue(fields, "ItemType"))
		if itemType == 0 {
			itemType = 1005
		}
		var levels []SkillLevel
		for propNo := int32(minVar); propNo <= int32(maxVar); propNo++ {
			key := strconv.Itoa(int(propNo))
			level := propNo - int32(minVar) + 1
			var propRows []kv
			if rows, exists := props[key]; exists {
				propRows = rows
				if parsedLevel, valid := strconv.Atoi(lastValue(rows, "Level")); valid == nil && parsedLevel > 0 {
					level = int32(parsedLevel)
				}
			}
			entry := SkillLevel{Level: level}
			if exp, errExp := strconv.Atoi(lastValue(propRows, "UpgradeExp")); errExp == nil && exp >= 0 {
				entry.NextUpgradeExp = int32(exp)
			}
			if dec, errDec := strconv.Atoi(lastValue(propRows, "Consumedec")); errDec == nil && dec >= 0 {
				entry.ConsumeDec = int32(dec)
			}
			for _, row := range propRows {
				pack := normalizePackID(row.value) // 不叫 id：外层的 id 是技能名（下面 levelExp 还要用）
				if pack == "" {
					continue
				}
				switch strings.TrimSpace(row.key) {
				case "@PropModifyPackRec":
					entry.Prop = append(entry.Prop, pack)
				case "@SkillModifyPackRec":
					entry.Skill = append(entry.Skill, pack)
				case "@BuffModifyPackRec":
					entry.Buff = append(entry.Buff, pack)
				}
			}
			levels = append(levels, entry)
		}
		sort.SliceStable(levels, func(i, j int) bool { return levels[i].Level < levels[j].Level })
		if rows := levelExp[strings.ToLower(id)]; len(rows) > 0 {
			for i := range levels {
				if exp, exists := rows[levels[i].Level]; exists {
					levels[i].NextUpgradeExp = exp
				}
			}
		}
		if len(levels) == 0 {
			continue
		}
		qType, _ := strconv.Atoi(lastValue(staticFields, "QingGongType"))
		qTypeID, _ := strconv.Atoi(lastValue(fields, "QTypeID"))
		c.byID[id] = Skill{
			ID:           id,
			Name:         lastValue(fields, "Name"),
			ItemType:     int32(itemType),
			QTypeID:      int32(qTypeID),
			StaticData:   int32(staticData),
			MinVarPropNo: int32(minVar),
			MaxVarPropNo: int32(maxVar),
			Level:        levels[0].Level,
			MaxLevel:     levels[len(levels)-1].Level,
			Levels:       levels,
			QingGongName: lastValue(staticFields, "QingGongName"),
			QingGongType: int32(qType),
			Quality:      quality[id],
			WuXing:       wuXing[id],
		}
	}
	if len(c.byID) == 0 {
		return nil, fmt.Errorf("qinggong: %s 的 share/skill/qinggong/qgskill.ini 没有 QGSkill 节", root)
	}
	return c, nil
}

// loadBaseInfo share/faculty/wuxuebaseinfo.ini 的 nQuality / nWuXing（节名＝技能
// ConfigID）。文件缺席 / 解析失败给空表——View46 行的 Quality / WuXing 两列零省。
func loadBaseInfo(root string) (quality, wuXing map[string]int32) {
	quality, wuXing = map[string]int32{}, map[string]int32{}
	data, err := sharedata.ReadTextFile(filepath.Join(root, "share", "faculty", "wuxuebaseinfo.ini"))
	if err != nil {
		return quality, wuXing
	}
	_ = fskit.ParseItems(data, func(section, key, value string) error {
		value = strings.TrimSpace(value)
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return nil
		}
		switch strings.TrimSpace(key) {
		case "nQuality":
			quality[section] = int32(n)
		case "nWuXing":
			wuXing[section] = int32(n)
		}
		return nil
	})
	return quality, wuXing
}

func readSections(path string) ([]string, map[string][]kv, error) {
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		return nil, nil, err
	}
	return parseSections(data)
}

// normalizePackID 包引用只认十进制数字串（原表偶发尾随脏字符，如
// "@PropModifyPackRec=32661."）。
func normalizePackID(value string) string {
	for _, field := range strings.FieldsFunc(strings.TrimSpace(value), func(r rune) bool { return r < '0' || r > '9' }) {
		if field == "" {
			continue
		}
		if _, err := strconv.ParseUint(field, 10, 32); err == nil {
			return field
		}
	}
	return ""
}

// Lookup 按技能 ConfigID 取。
func (c *SkillCatalog) Lookup(id string) (Skill, bool) {
	if c == nil {
		return Skill{}, false
	}
	skill, ok := c.byID[strings.TrimSpace(id)]
	return skill, ok
}

// Count 技能数。
func (c *SkillCatalog) Count() int {
	if c == nil {
		return 0
	}
	return len(c.byID)
}

// All 按页序（索引表缺席时文件序）的全部技能。
func (c *SkillCatalog) All() []Skill {
	if c == nil {
		return nil
	}
	seen := make(map[string]bool, len(c.byID))
	out := make([]Skill, 0, len(c.byID))
	for _, id := range c.order {
		if skill, ok := c.byID[id]; ok && !seen[id] {
			seen[id] = true
			out = append(out, skill)
		}
	}
	for _, id := range sortedKeys(c.byID) {
		if skill, ok := c.byID[id]; ok && !seen[id] {
			seen[id] = true
			out = append(out, skill)
		}
	}
	return out
}

// RestrictToIndex 只留客户端索引表收录的技能并采用索引表页序（索引表与本目录
// 没有交集时不动）。返回剔掉的数量。
func (c *SkillCatalog) RestrictToIndex(index *Index) int {
	if c == nil || index == nil {
		return 0
	}
	order := make([]string, 0, len(index.skills))
	kept := make(map[string]bool, len(index.skills))
	for _, id := range index.skills {
		if _, ok := c.byID[id]; !ok {
			continue
		}
		if kept[id] {
			continue
		}
		kept[id] = true
		order = append(order, id)
	}
	if len(order) == 0 {
		return 0
	}
	dropped := 0
	for id := range c.byID {
		if !kept[id] {
			delete(c.byID, id)
			dropped++
		}
	}
	c.order = order
	return dropped
}

// ExcludePrefixes 按技能名前缀整批剔除（门派轻功 QG_SL_/QG_WD_…）。返回数量。
func (c *SkillCatalog) ExcludePrefixes(prefixes []string) int {
	if c == nil || len(prefixes) == 0 {
		return 0
	}
	dropped := 0
	for id := range c.byID {
		upper := strings.ToUpper(id)
		for _, prefix := range prefixes {
			if p := strings.ToUpper(strings.TrimSpace(prefix)); p != "" && strings.HasPrefix(upper, p) {
				delete(c.byID, id)
				dropped++
				break
			}
		}
	}
	return dropped
}

// AddSkills 追加技能到页序末尾（已存在的不重复）。返回新增数量。
func (c *SkillCatalog) AddSkills(skills []Skill) int {
	if c == nil {
		return 0
	}
	added := 0
	for _, skill := range skills {
		if skill.ID == "" {
			continue
		}
		if _, exists := c.byID[skill.ID]; exists {
			continue
		}
		c.byID[skill.ID] = skill
		c.order = append(c.order, skill.ID)
		added++
	}
	return added
}
