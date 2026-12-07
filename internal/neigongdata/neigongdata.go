// Package neigongdata 内功目录装载（服务端只读，客户端设计态 share 树
// 直读；移植 2433 线 cmd/protocol-probe/neigong_effects.go 的目录面；
// 效果面收 @PropModifyPackRec 属性包（proppack.ini）；档行的
// @SkillModifyPackRec 只记包号（RunningSkillPacks）——落点判别与进面板
// 在宿主，见 buffpacks.go）。
//
//	share/faculty/wuxuebaseinfo.ini    configId → nWuXing（五行/属性：
//	    内功 5=太极/6=阴柔/7=阳刚；缺行 0，客户端按 ≤0 退回缺省文案）、
//	    nQuality（品阶，View40 技能行的 Quality 列）
//	share/faculty/wuxuelevelinfo.ini   每级修炼曲线（r=level,total,speed），
//	    全部 configId 都收：内功 ng_* 书的 total = 升到该级所需修炼度、
//	    speed = 该级普通内修速度/分钟（官服 FillSpeed 属性原值，ng_* 书 172）；
//	    招式 CS_* 的 total 就是官服 View40 技能行 TotalFillValue 列（该级
//	    一行的值，大号 358 行逐行对上）
//	share/faculty/actfacultyinfo.ini   演武丹药行（r=level,价格比,丹药1..3；
//	    actfaculty.go——费用＝价格比×卡面值，收益＝卡面值×随机倍率）
//	share/skill/neigong/neigong.ini       节 mind_<QName>：QName/Name/
//	    StaticData/School（configId → 中文名、档区间索引与门派 / 势力代码；
//	    点数计算用；全目录枚举见 books.go）
//	share/skill/neigong/neigong_static.ini  StaticData → varprop 档区间
//	    （MinVarPropNo/MaxVarPropNo）＋ BelongType（阵营：ng_mp_yg 阳 /
//	    ng_mp_yr 阴 / ng_mp_tj 太极 / ng_jh 江湖）
//	share/skill/neigong/neigong_varprop.ini 档行：Level/NeiGongLevel/
//	    BufferID/BufferLevel/五维 Add（档缺 0）
//	share/modifypack/proppack.ini       @PropModifyPackRec 属性修改器包
//	    （r=Name,Value,Mode；Mode 0 直加——合并进档行的五维/资源 Add）
//	share/skill/buff_new.ini           buff 名 → StaticData（BufferInfo4
//	    CSV 首列 staticHex 的来源）
//
// 全部 best-effort：单档缺失/解析失败保持空表不废整目录（夹具仓/精简
// 部署可降级运行）。GBK ini 方言与 itemdata 同款（合法 UTF-8 直通，
// 否则 GB18030 转码）。
package neigongdata

import (
	"bufio"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// VarProp 一档 varprop 行（neigong_varprop.ini）。五维/资源 Add 已含
// @PropModifyPackRec 引用的 proppack.ini 修改器合并（Target 空/Mode 0
// 直加——2433 neigong_effects.go effect() 口径）。
type VarProp struct {
	Level        int32 // 档对应的书等级
	NeiGongLevel int32 // 实力轴（引擎 PowerLevel 数据源）
	BufferID     string
	BufferLevel  int32
	StrAdd       int32
	StaAdd       int32
	DexAdd       int32
	IngAdd       int32
	SpiAdd       int32
	// 资源 Add（proppack 合成面；varprop 直列无这些键）。
	MaxHPAdd       int32
	MaxMPAdd       int32
	MaxParryAdd    int32
	MinMagicDefAdd int32
}

// propPackRow proppack.ini 一行修改器（r=Name,Value,Mode；技能包多一
// 位 Target 前缀，本面只收属性包）。
type propPackRow struct {
	name  string
	value int32
	mode  int32
}

// BookMeta neigong.ini 书行（节 mind_<QName>）：显示名与档区间索引，
// 内功点数计算（gm ngpoint）用。
type BookMeta struct {
	Name       string
	StaticData int32
	// School 门派 / 势力代码（neigong.ini School，如 ng_sl 少林、ng_jh 江湖；
	// 行里没写为空）。客户端数据里没有代码→中文名的对照表，显示名在宿主
	//（fssoloworld gm ngbooks）。
	School string
}

// Catalog 内功目录（进程级只读缓存）。
type Catalog struct {
	wuXing      map[string]int32                   // configId → nWuXing
	quality     map[string]int32                   // configId → nQuality（招式品阶，View40 行 Quality）
	levelTotals map[string]map[int32]int32         // configId → level → total
	levelSpeeds map[string]map[int32]int32         // configId → level → speed（普通内修/分钟）
	actFaculty  map[string]map[int32]ActFacultyRow // configId → level → 演武丹药行（actfaculty.go）
	ranges      map[int32]modernRange              // StaticData → varprop 档区间
	belong      map[int32]string                   // StaticData → BelongType（阵营）
	varProps    map[int32]VarProp                  // VarPropNo → 档行（pack 已合并）
	varPacks    map[int32][]int32                  // VarPropNo → @PropModifyPackRec 列表
	// 档行的 @SkillModifyPackRec（源表序；逗号两侧空白去掉）。按键名是技能参数包，
	// 但客户端树里内功档 24,016 行全部指向 2893 / 2894 / 2895——不在 skillpack.ini，
	// 落在 proppack 的「刚伤害 +965 / 970 / 975」：是不是属性包由宿主判别。
	skillVarPacks map[int32][]string
	propPacks     map[int32][]propPackRow // proppack.ini 节号 → 修改器行
	books         map[string]BookMeta     // configId（QName）→ 书行
	buffStatic    map[string]uint32       // buff 名 → StaticData
	// 内功常驻 buff 层（buffpacks.go）：buff StaticData → buff_varprop 档区间；
	// buff 档号 → 该档的 @PropModifyPackRec（只收带包的档）。
	buffVarRanges map[int32]modernRange
	buffVarPacks  map[int32][]string
	// buffVarEquipPacks 常驻 buff 等级档上「按已穿武器类型生效」的条件属性包
	//（buff_varprop 的 @EquipModifyPackRec → modifypack/equippack；RunningEquipPacks）。
	buffVarEquipPacks map[int32][]string
	titles            []titleBand // 称号阶梯（facultylevel.ini [config]，点数升序）
	source            string
}

type modernRange struct {
	min, max int32
}

// WuXingOf configId 的五行/属性（未收录 0）。
func (c *Catalog) WuXingOf(configID string) int32 {
	if c == nil {
		return 0
	}
	return c.wuXing[configID]
}

// QualityOf configId 的品阶（wuxuebaseinfo nQuality；未收录 / 缺列 0）——招式行的
// Quality 列（官服大号 479 行逐行对上）。
func (c *Catalog) QualityOf(configID string) int32 {
	if c == nil {
		return 0
	}
	return c.quality[configID]
}

// LevelFill configId 在 level 级那一行的修炼度（wuxuelevelinfo r=level,total 的第二列）；
// 曲线缺该级 ok=false。招式行拿它当 TotalFillValue（官服大号 358 行逐行对上，是「该级
// 一行」的值、不是累计）。
func (c *Catalog) LevelFill(configID string, level int32) (int32, bool) {
	return c.LevelTotal(configID, level)
}

// LevelTotal 升到 level 级所需累计修炼度（configId 曲线缺该级时 ok=false，
// 调用方回退自然曲线）。
func (c *Catalog) LevelTotal(configID string, level int32) (int32, bool) {
	if c == nil {
		return 0, false
	}
	total, ok := c.levelTotals[configID][level]
	return total, ok
}

// LevelSpeed configId 的书在 level 级的普通内修速度（修炼度/分钟；
// wuxuelevelinfo.ini 第三列，客户端 faculty_query:GetFillSpeed 同源——
// 官服 FillSpeed 属性原值）。曲线缺该级或列值非正时 ok=false，调用方
// 回退缺省速度。
func (c *Catalog) LevelSpeed(configID string, level int32) (int32, bool) {
	if c == nil {
		return 0, false
	}
	speed, ok := c.levelSpeeds[configID][level]
	if !ok || speed <= 0 {
		return 0, false
	}
	return speed, true
}

// LevelRows configId 在 wuxuelevelinfo.ini 里的行数。曲线只列「还能升的层」：可修炼
// 满层＝行数＋1（内功 目录 36＝曲线 35＋1、轻功 静态 5＝曲线 4＋1、招式 书的最高
// 上限＝曲线行数＋1；官服大号 View40 行 MaxLevel 最高 13＝曲线 12＋1）。多数招式
// 12、其次 13；目录逐级行数（20）只是静态表预留行。没有节 0（NPC / 怪物招式）。
func (c *Catalog) LevelRows(configID string) int {
	if c == nil {
		return 0
	}
	return len(c.levelTotals[configID])
}

// VarPropRow StaticData 的书在 level 级的 varprop 档行（区间内按 Level
// 匹配；2433 线 varPropRow 同序）。
func (c *Catalog) VarPropRow(staticData, level int32) (VarProp, bool) {
	if c == nil {
		return VarProp{}, false
	}
	entry, exists := c.ranges[staticData]
	if !exists || entry.min <= 0 || entry.max < entry.min {
		return VarProp{}, false
	}
	for id := entry.min; id <= entry.max; id++ {
		if candidate, ok := c.varProps[id]; ok && candidate.Level == level {
			return candidate, true
		}
	}
	return VarProp{}, false
}

// NeiGongPoint 某门内功 level 层的内功点数（江湖实力称号轴，玩家侧属性
// 名 PhaseNeiGongLevel 的单门分量）：varprop 行 [MinVarPropNo+Level-1] 的
// NeiGongLevel 列——fxgamelogic GetNgPowerForShm 反汇编定式（曲线是逐行
// 数据表、各档斜率不同，勿拟合公式）。档缺/越界 ok=false。
func (c *Catalog) NeiGongPoint(staticData, level int32) (int32, bool) {
	if c == nil {
		return 0, false
	}
	entry, ok := c.ranges[staticData]
	if !ok || entry.min <= 0 || entry.max < entry.min || level < 1 {
		return 0, false
	}
	row := entry.min + level - 1
	if row > entry.max {
		return 0, false
	}
	point, ok := c.varProps[row]
	return point.NeiGongLevel, ok
}

// MaxLevelOf 书的数据满层（档区间行数；未知 0）。
func (c *Catalog) MaxLevelOf(staticData int32) int32 {
	if c == nil {
		return 0
	}
	entry, ok := c.ranges[staticData]
	if !ok || entry.min <= 0 || entry.max < entry.min {
		return 0
	}
	return entry.max - entry.min + 1
}

// BelongTypeOf 书的阵营（neigong_static BelongType；ng_mp_yg 阳 / ng_mp_yr
// 阴 / ng_mp_tj 太极 / ng_jh 江湖；未收录空串）。
func (c *Catalog) BelongTypeOf(staticData int32) string {
	if c == nil {
		return ""
	}
	return c.belong[staticData]
}

// BookMetaOf configId（QName）的书行（neigong.ini；未收录 ok=false）。
func (c *Catalog) BookMetaOf(configID string) (BookMeta, bool) {
	if c == nil {
		return BookMeta{}, false
	}
	meta, ok := c.books[configID]
	return meta, ok
}

// BuffStaticData buff 名的 StaticData（BufferInfo4 CSV 首列）。
func (c *Catalog) BuffStaticData(buffID string) (uint32, bool) {
	if c == nil {
		return 0, false
	}
	static, ok := c.buffStatic[buffID]
	return static, ok
}

// Count 诊断面：收录的五行行数。
func (c *Catalog) Count() int {
	if c == nil {
		return 0
	}
	return len(c.wuXing)
}

// Source 来源描述。
func (c *Catalog) Source() string {
	if c == nil {
		return ""
	}
	return c.source
}

// Load 从数据根装载目录（root/share/…）。全部 best-effort：核心档
// （wuxuebaseinfo）缺席才整体报错，其余单档失败降级空表。
func Load(root string) (*Catalog, error) {
	catalog := &Catalog{
		wuXing:        map[string]int32{},
		quality:       map[string]int32{},
		levelTotals:   map[string]map[int32]int32{},
		levelSpeeds:   map[string]map[int32]int32{},
		actFaculty:    map[string]map[int32]ActFacultyRow{},
		ranges:        map[int32]modernRange{},
		belong:        map[int32]string{},
		varProps:      map[int32]VarProp{},
		varPacks:      map[int32][]int32{},
		skillVarPacks: map[int32][]string{},
		propPacks:     map[int32][]propPackRow{},
		books:         map[string]BookMeta{},
		buffStatic:    map[string]uint32{},

		buffVarRanges:     map[int32]modernRange{},
		buffVarPacks:      map[int32][]string{},
		buffVarEquipPacks: map[int32][]string{},
		source:            root,
	}
	base := func(parts ...string) string {
		return filepath.Join(append([]string{root, "share"}, parts...)...)
	}
	if err := parseINI(base("faculty", "wuxuebaseinfo.ini"), func(section, key, value string) error {
		if key != "nWuXing" && key != "nQuality" {
			return nil
		}
		parsed, err := parseInt32(value)
		if err != nil {
			return nil
		}
		if key == "nWuXing" {
			catalog.wuXing[section] = parsed
		} else {
			catalog.quality[section] = parsed
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("neigongdata: wuxuebaseinfo: %w", err)
	}
	if len(catalog.wuXing) == 0 {
		return nil, fmt.Errorf("neigongdata: %s 无 nWuXing 行", root)
	}
	_ = parseINI(base("faculty", "wuxuelevelinfo.ini"), func(section, key, value string) error {
		if key != "r" || section == "" {
			return nil
		}
		parts := strings.Split(value, ",")
		if len(parts) < 2 {
			return nil
		}
		level, err := parseInt32(parts[0])
		if err != nil {
			return nil
		}
		total, err := parseInt32(parts[1])
		if err != nil {
			return nil
		}
		if catalog.levelTotals[section] == nil {
			catalog.levelTotals[section] = map[int32]int32{}
		}
		catalog.levelTotals[section][level] = total
		// 第三列 = 该级内修速度/分钟（缺列或非正值不收录）。
		if len(parts) >= 3 {
			if speed, err := parseInt32(parts[2]); err == nil && speed > 0 {
				if catalog.levelSpeeds[section] == nil {
					catalog.levelSpeeds[section] = map[int32]int32{}
				}
				catalog.levelSpeeds[section][level] = speed
			}
		}
		return nil
	})
	// neigong.ini 书行（节 mind_<QName>；QName/StaticData 齐才收录，Name
	// 可缺）。缺席降级：点数计算的未学书查询不可用，已学书走存档 StaticData。
	type bookSection struct {
		qName, name string
		school      string
		staticData  int32
		plain       bool // 节名不带 mind_ 前缀（江湖行）
	}
	bookSections := map[string]bookSection{}
	_ = parseINI(base("skill", "neigong", "neigong.ini"), func(section, key, value string) error {
		meta := bookSections[section]
		meta.plain = !strings.HasPrefix(section, "mind_")
		switch key {
		case "QName":
			meta.qName = strings.TrimSpace(value)
		case "Name":
			meta.name = strings.TrimSpace(value)
		case "School":
			meta.school = strings.TrimSpace(value)
		case "StaticData":
			meta.staticData, _ = parseInt32(value)
		}
		bookSections[section] = meta
		return nil
	})
	// 同一 QName 常两节并存：[mind_<QName>]（门派行）与 [<QName>]（江湖行），
	// StaticData 相差 1000、名字也不总相同（真实表 269 个 QName 里 129 个
	// 如此）。取江湖行——官服 View43 书行的 StaticData 发的就是它（坐忘功
	// 发 1 不是 1001）；只有门派行的 QName 照收。map 遍历序随机，须显式比
	// 优先级，不能让后到者覆盖。
	picked, pickedPlain := map[string]BookMeta{}, map[string]bool{}
	for _, meta := range bookSections {
		if meta.qName == "" || meta.staticData <= 0 {
			continue
		}
		if _, seen := picked[meta.qName]; seen && (pickedPlain[meta.qName] || !meta.plain) {
			continue // 已取到江湖行，或两行同为门派行（先到者留）
		}
		picked[meta.qName] = BookMeta{Name: meta.name, StaticData: meta.staticData, School: meta.school}
		pickedPlain[meta.qName] = meta.plain
	}
	catalog.books = picked
	_ = parseINI(base("skill", "neigong", "neigong_static.ini"), func(section, key, value string) error {
		id, err := strconv.ParseInt(section, 10, 32)
		if err != nil {
			return nil
		}
		entry := catalog.ranges[int32(id)]
		switch key {
		case "MinVarPropNo":
			entry.min, _ = parseInt32(value)
		case "MaxVarPropNo":
			entry.max, _ = parseInt32(value)
		case "BelongType":
			catalog.belong[int32(id)] = strings.TrimSpace(value)
		}
		catalog.ranges[int32(id)] = entry
		return nil
	})
	_ = parseINI(base("skill", "neigong", "neigong_varprop.ini"), func(section, key, value string) error {
		id, err := strconv.ParseInt(section, 10, 32)
		if err != nil {
			return nil
		}
		record := catalog.varProps[int32(id)]
		var parseErr error
		switch key {
		case "Level":
			record.Level, parseErr = parseInt32(value)
		case "NeiGongLevel":
			record.NeiGongLevel, parseErr = parseInt32(value)
		case "BufferID":
			record.BufferID = strings.TrimSpace(value)
		case "BufferLevel":
			record.BufferLevel, parseErr = parseInt32(value)
		case "@PropModifyPackRec":
			// 修改器包引用（单值或逗号列表；@SkillModifyPackRec 是下一支，只记包号）。
			for _, part := range strings.Split(value, ",") {
				if pack, err := parseInt32(part); err == nil {
					catalog.varPacks[int32(id)] = append(catalog.varPacks[int32(id)], pack)
				}
			}
		case "@SkillModifyPackRec":
			for _, part := range strings.Split(value, ",") {
				if part = strings.TrimSpace(part); part != "" {
					catalog.skillVarPacks[int32(id)] = append(catalog.skillVarPacks[int32(id)], part)
				}
			}
		case "StrAdd", "StaAdd", "DexAdd", "IngAdd", "SpiAdd":
			var parsed int32
			parsed, parseErr = parseInt32(value)
			if parseErr == nil {
				switch key {
				case "StrAdd":
					record.StrAdd = parsed
				case "StaAdd":
					record.StaAdd = parsed
				case "DexAdd":
					record.DexAdd = parsed
				case "IngAdd":
					record.IngAdd = parsed
				case "SpiAdd":
					record.SpiAdd = parsed
				}
			}
		}
		if parseErr != nil {
			return nil
		}
		catalog.varProps[int32(id)] = record
		return nil
	})
	_ = parseINI(base("skill", "buff_new.ini"), func(section, key, value string) error {
		if key != "StaticData" {
			return nil
		}
		if parsed, err := strconv.ParseUint(strings.TrimSpace(value), 10, 32); err == nil {
			catalog.buffStatic[section] = uint32(parsed)
		}
		return nil
	})
	// 内功常驻 buff 层（buffpacks.go）：buff_static 的档区间（节名＝buff 的
	// StaticData）与 buff_varprop 里带属性包的档。两档缺席降级为空表（常驻
	// buff 不给属性）。
	_ = parseINI(base("skill", "buff_static.ini"), func(section, key, value string) error {
		st, err := strconv.ParseInt(strings.TrimSpace(section), 10, 32)
		if err != nil {
			return nil
		}
		rng := catalog.buffVarRanges[int32(st)]
		switch key {
		case "MinVarPropNo":
			if v, err := parseInt32(value); err == nil {
				rng.min = v
			}
		case "MaxVarPropNo":
			if v, err := parseInt32(value); err == nil {
				rng.max = v
			}
		default:
			return nil
		}
		catalog.buffVarRanges[int32(st)] = rng
		return nil
	})
	_ = parseINI(base("skill", "buff_varprop.ini"), func(section, key, value string) error {
		if key != "@PropModifyPackRec" && key != "@EquipModifyPackRec" {
			return nil
		}
		id, err := strconv.ParseInt(strings.TrimSpace(section), 10, 32)
		if err != nil {
			return nil
		}
		for _, part := range strings.Split(value, ",") {
			if part = strings.TrimSpace(part); part != "" {
				if key == "@PropModifyPackRec" {
					catalog.buffVarPacks[int32(id)] = append(catalog.buffVarPacks[int32(id)], part)
				} else {
					catalog.buffVarEquipPacks[int32(id)] = append(catalog.buffVarEquipPacks[int32(id)], part)
				}
			}
		}
		return nil
	})
	// proppack.ini 修改器包（r=Name,Value,Mode；技能包形态 Name 位是
	// Target 前缀——首段可数值判别，本面只收三段属性行）。缺席降级空表
	//（资源 Add 全零）。
	_ = parseINI(filepath.Join(root, "share", "modifypack", "proppack.ini"), func(section, key, value string) error {
		if key != "r" {
			return nil
		}
		id, err := strconv.ParseInt(section, 10, 32)
		if err != nil {
			return nil
		}
		parts := strings.Split(value, ",")
		for len(parts) > 0 && strings.TrimSpace(parts[0]) == "" {
			parts = parts[1:]
		}
		if len(parts) < 3 {
			return nil
		}
		amount, err1 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		mode, err2 := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 32)
		if err1 != nil || err2 != nil {
			return nil
		}
		catalog.propPacks[int32(id)] = append(catalog.propPacks[int32(id)], propPackRow{
			name: strings.TrimSpace(parts[0]), value: int32(amount), mode: int32(mode)})
		return nil
	})
	// 档行的 pack 合并（Target 空/Mode 0 直加——2433 effect() 口径；
	// 五维/资源 Add 累加进档行返回值）。
	for id, packs := range catalog.varPacks {
		record := catalog.varProps[id]
		for _, pack := range packs {
			for _, modifier := range catalog.propPacks[pack] {
				if modifier.mode != 0 {
					continue
				}
				switch modifier.name {
				case "StrAdd":
					record.StrAdd += modifier.value
				case "StaAdd":
					record.StaAdd += modifier.value
				case "DexAdd":
					record.DexAdd += modifier.value
				case "IngAdd":
					record.IngAdd += modifier.value
				case "SpiAdd":
					record.SpiAdd += modifier.value
				case "MaxHPAdd":
					record.MaxHPAdd += modifier.value
				case "MaxMPAdd":
					record.MaxMPAdd += modifier.value
				case "MaxParryAdd":
					record.MaxParryAdd += modifier.value
				case "MinMagicDefAdd":
					record.MinMagicDefAdd += modifier.value
				}
			}
		}
		catalog.varProps[id] = record
	}
	// 称号阶梯（facultylevel.ini）。缺席降级：TitleFor 按算式回落。
	catalog.loadTitles(base)
	// 演武丹药行（actfaculty.go）。缺席降级：演武选卡按表缺行拒收。
	catalog.loadActFaculty(base("faculty", "actfacultyinfo.ini"))
	return catalog, nil
}

// parseINI GBK ini 方言迭代（; / // 注释；[节] 键=值）。文件缺席返回错误，
// 行级畸形静默跳过。
func parseINI(path string, consume func(section, key, value string) error) error {
	raw, err := res.ReadFile(path)
	if err != nil {
		return err
	}
	if !utf8.Valid(raw) {
		if decoded, derr := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); derr == nil {
			raw = decoded
		}
	}
	scanner := bufio.NewScanner(strings.NewReader(string(raw)))
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	section := ""
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "//") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found || section == "" {
			continue
		}
		if err := consume(section, strings.TrimSpace(key), value); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func parseInt32(value string) (int32, error) {
	parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32)
	if err != nil {
		return 0, err
	}
	return int32(parsed), nil
}
