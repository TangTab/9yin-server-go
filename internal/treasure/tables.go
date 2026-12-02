// Package treasure 异宝（宝物，treasure_ 族）的规则与数据表——自参考服
// 9yin-go-server2 的 treasure_* 家族移植（装备系统模型设计书「异宝」章）。
//
// 词条是「双轨」：
//   - 显示/权威轨：RandomPropRec / RandomSkillRec 记录行，ID 是 propstore.ini /
//     skillstore.ini 的节号（客户端按节号渲染 tips_<PropName> 文案）——落在
//     rolestate.TreasureState，是玩家看到什么就加什么的权威；
//   - 战斗轨：proppack / skillpack 包 id，落 rolestate.ItemTraits.Props / Skills，
//     面板 equipSource 与招式加成按既有路径消费。
//
// 与参考服的订正：参考服的战斗轨区段（start/count/step/min）有 8 族在真实
// proppack.ini 里并不存在，它靠「战斗轨不读、直接按显示值累加」兜住。本仓战斗
// 走包行语义，所以装载期按 propstore PropName 扫真实 proppack 建「显示值 →
// 包 id」表，掷出的显示值与生效包一一对应。
//
// 规则表在 <数据根>/share/rule/randomequiprule/：propstore / skillstore /
// limitelist / hhttreasuretaolu / tersureaddtaolu / sdupgradetersure /
// skillrefreshstorehhtmp+jh。单表缺席只降级（记入 Missing），不报错。
package treasure

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// ruleDir 规则表相对数据根的目录。
const ruleDir = "share/rule/randomequiprule"

// SubSkillRef skillstore 一条 SubSkill 行：「招式 ConfigID, 伤害分支」。
type SubSkillRef struct {
	Skill      string // 招式 ConfigID（CS_gb_dgbf01 / wuji_CS_gb_dgbf02…）
	DamageProp string // 伤害分支（PhyDamageAdd…）——宝物「每击伤害＋N」加到招式的这个参数
}

// SkillstoreRow skillstore.ini 的一节：一个招式（可写多条 SubSkill，如无忌变体）。
type SkillstoreRow struct {
	Index       int32         // 节号 [N]（RandomSkillRec col0）
	Skill       string        // 首条 SubSkill 的招式 ConfigID（CS_gb_dgbf01）
	DamageProp  string        // 首条 SubSkill 的伤害分支（PhyDamageAdd…）
	Taolu       string        // TaoLu 套路 ConfigID（小写，分组键）
	LimitListNo int32         // 数值区间段号（limitelist.ini）
	Subs        int32         // SubSkill 变体数
	SubSkills   []SubSkillRef // 全部 SubSkill 行（战斗轨按它展开）
}

// Skillstore skillstore.ini 的套路分组视图。
type Skillstore struct {
	Rows       []SkillstoreRow
	ByIndex    map[int32]SkillstoreRow
	Groups     map[string][]int // 套路 → Rows 下标
	GroupNames []string         // ≥ jadeSkillMin 行的套路名（翡翠单套路掷取池）
}

// TaoluSkillDef 套路数字 id 下的一条招式段（hhttreasuretaolu + skillstore）。
type TaoluSkillDef struct {
	StoreIndex  int32
	LimitListNo int32
}

// AddTaoluTable tersureaddtaolu.ini：副套路定价与稀有度规则。
type AddTaoluTable struct {
	OpenCost, SetCost []Tier
	CostID            map[int32]map[int32]int32 // costID → 槽号 → 火浣台数
	Slots             int32
	GupuNames         map[string]bool // 古谱武学名单（最多占 1 个副套路槽）
	GrandPropList     [][]int32       // 三件套属性组（稀有度判定）
	GrandPropExList   [][]int32       // 与上一一对应的特征属性组
}

// Tier "low,high,value" 区间档（下界开、上界闭；下界可为 -1）。
type Tier struct{ Low, High, Value int32 }

// UpgradeRule sdupgradetersure.ini 的一档精炼规则。
type UpgradeRule struct {
	ReqLevel int32 // 精炼后实力限制
	QLV      int32 // 精炼后等级
	Step     int32 // 进程档（TersureLevel）
	StuffNum int32 // 消耗火浣台数
}

// RefreshPool skillrefreshstore<kind><type>.ini 技能洗炼换套路池。
type RefreshPool struct {
	Other   []int32
	Special [][3]int32 // {lo, hi, 模板号}
}

// Tables 一次装载得到的全部宝物规则表。
type Tables struct {
	Source  string
	Missing []string // 缺席的表（文件名；对应功能降级）

	propNames    map[int32]string           // propstore 节号 → PropName
	familyValue  map[int32][]int32          // propstore 节号 → 可掷显示值（升序；有战斗包的值）
	familyPack   map[int32]map[int32]string // propstore 节号 → 显示值 → proppack id
	store        *Skillstore
	limitList    map[int32][][2]int32 // limitelist 段号 → 一级一行 {min,max}
	limitByStore map[int32]int32      // skillstore 节号 → limitelist 段号

	taoluNameByNum   map[int32]string
	taoluNumByName   map[string]int32
	taoluNameByStore map[int32]string
	taoluRowsByNum   map[int32][]TaoluSkillDef
	gradeOfName      map[string]int32 // 套路名 → 品阶
	specialCost      map[int32]int32  // 模板号 → 套路值
	normalCost       map[int32]int32  // 品阶 → 套路值
	normalCostMax    int32

	addTaolu     *AddTaoluTable
	upgrade      map[int32]UpgradeRule
	refreshPools map[int32]*RefreshPool

	names map[string]string // ConfigID → 显示名（stringname.idres）
}

// Load 从数据根装载宝物规则表。packs 是人物属性包（proppack）——可为 nil（显示轨照常，
// 战斗轨为空）。skillPacks 保留参数位但不再参与：招式行（每击伤害）没有对应的包，结算侧
// 按 CombatSkillAdds 现查。
func Load(root string, packs, _ *modifypack.Set) *Tables {
	t := &Tables{
		Source:           root,
		propNames:        map[int32]string{},
		familyValue:      map[int32][]int32{},
		familyPack:       map[int32]map[int32]string{},
		limitList:        map[int32][][2]int32{},
		limitByStore:     map[int32]int32{},
		taoluNameByNum:   map[int32]string{},
		taoluNumByName:   map[string]int32{},
		taoluNameByStore: map[int32]string{},
		taoluRowsByNum:   map[int32][]TaoluSkillDef{},
		gradeOfName:      map[string]int32{},
		specialCost:      map[int32]int32{},
		normalCost:       map[int32]int32{},
		upgrade:          map[int32]UpgradeRule{},
		refreshPools:     map[int32]*RefreshPool{},
		names:            map[string]string{},
	}
	t.loadPropstore()
	t.loadSkillstore()
	t.loadLimitList()
	t.loadTaolu()
	t.loadAddTaolu()
	t.loadUpgrade()
	t.loadRefreshPools()
	t.indexCombatPacks(packs)
	if names, _, err := sharedata.ReadIDres(filepath.Join(root, "text", "chineses", "stringname.idres")); err == nil {
		t.names = names
	}
	return t
}

// ItemName 显示名（stringname.idres）；没有给 ConfigID 本身（提示文案的道具名参数用）。
func (t *Tables) ItemName(configID string) string {
	if name := t.names[configID]; name != "" {
		return name
	}
	return configID
}

// read 读一张规则表；缺席记入 Missing 返回 nil。
func (t *Tables) read(name string) []byte {
	path := filepath.Join(t.Source, filepath.FromSlash(ruleDir), name)
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		t.Missing = append(t.Missing, name)
		return nil
	}
	return data
}

// sections 读表并按节解析；缺席或解析失败返回 nil（已记 Missing））。
func (t *Tables) sections(name string) []fskit.Section {
	data := t.read(name)
	if data == nil {
		return nil
	}
	return fskit.ParseSections(data)
}

func atoi(s string) int {
	v, _ := strconv.Atoi(strings.TrimSpace(s))
	return v
}

// loadPropstore propstore.ini：节号 → PropName（客户端 tips_<PropName>）。
func (t *Tables) loadPropstore() {
	for _, sec := range t.sections("propstore.ini") {
		no, err := strconv.Atoi(strings.TrimSpace(sec.Name))
		if err != nil {
			continue
		}
		for i, key := range sec.Keys {
			if strings.EqualFold(strings.TrimSpace(key), "PropName") {
				t.propNames[int32(no)] = strings.TrimSpace(sec.Values[i])
			}
		}
	}
}

// loadSkillstore skillstore.ini：一节一个招式，按 TaoLu 分组。
func (t *Tables) loadSkillstore() {
	secs := t.sections("skillstore.ini")
	if secs == nil {
		return
	}
	store := &Skillstore{ByIndex: map[int32]SkillstoreRow{}, Groups: map[string][]int{}}
	for _, sec := range secs {
		no, err := strconv.Atoi(strings.TrimSpace(sec.Name))
		if err != nil || no < 0 {
			continue
		}
		row := SkillstoreRow{Index: int32(no)}
		for i, key := range sec.Keys {
			value := strings.TrimSpace(sec.Values[i])
			switch {
			case strings.EqualFold(strings.TrimSpace(key), "SubSkill"):
				parts := strings.SplitN(value, ",", 2)
				ref := SubSkillRef{Skill: strings.TrimSpace(parts[0])}
				if len(parts) == 2 {
					ref.DamageProp = strings.TrimSpace(parts[1])
				}
				row.SubSkills = append(row.SubSkills, ref)
				if row.Subs == 0 {
					row.Skill, row.DamageProp = ref.Skill, ref.DamageProp
				}
				row.Subs++
			case strings.EqualFold(strings.TrimSpace(key), "TaoLu"):
				row.Taolu = strings.ToLower(value)
			case strings.EqualFold(strings.TrimSpace(key), "LimitListNo"):
				row.LimitListNo = int32(atoi(value))
			}
		}
		if row.Skill == "" || row.Taolu == "" {
			// 无套路的段仍登记数值段（「可洗练最大属性」列按招式取区间）。
			if row.LimitListNo > 0 {
				t.limitByStore[row.Index] = row.LimitListNo
			}
			continue
		}
		store.Rows = append(store.Rows, row)
		store.ByIndex[row.Index] = row
		if row.LimitListNo > 0 {
			t.limitByStore[row.Index] = row.LimitListNo
		}
	}
	for i, row := range store.Rows {
		store.Groups[row.Taolu] = append(store.Groups[row.Taolu], i)
	}
	for taolu, idx := range store.Groups {
		if len(idx) >= jadeSkillMin {
			store.GroupNames = append(store.GroupNames, taolu)
		}
	}
	t.store = store
}

// loadLimitList limitelist.ini：段内逐行 r=min,max（第 N 行＝等级 N）。
func (t *Tables) loadLimitList() {
	for _, sec := range t.sections("limitelist.ini") {
		no, err := strconv.Atoi(strings.TrimSpace(sec.Name))
		if err != nil {
			continue
		}
		rows := make([][2]int32, 0, len(sec.Keys))
		for i, key := range sec.Keys {
			if !strings.EqualFold(strings.TrimSpace(key), "r") {
				continue
			}
			nums := strings.SplitN(strings.TrimSpace(sec.Values[i]), ",", 2)
			if len(nums) != 2 {
				continue
			}
			lo, hi := atoi(nums[0]), atoi(nums[1])
			rows = append(rows, [2]int32{int32(lo), int32(hi)})
		}
		if len(rows) > 0 {
			t.limitList[int32(no)] = rows
		}
	}
}

// loadTaolu hhttreasuretaolu.ini：[taolu] 套路名=数字 id；[taolu_quality] 品阶；
// [special_cost] / [normal_cost] 套路指定定价。
func (t *Tables) loadTaolu() {
	for _, sec := range t.sections("hhttreasuretaolu.ini") {
		switch strings.ToLower(strings.TrimSpace(sec.Name)) {
		case "taolu":
			for i, key := range sec.Keys {
				num := atoi(sec.Values[i])
				if num <= 0 {
					continue
				}
				name := strings.ToLower(strings.TrimSpace(key))
				t.taoluNumByName[name] = int32(num)
				t.taoluNameByNum[int32(num)] = name
			}
		case "taolu_quality":
			for i, key := range sec.Keys {
				grade := atoi(key)
				for _, code := range strings.Split(sec.Values[i], ",") {
					code = strings.ToLower(strings.TrimSpace(code))
					if code != "" {
						t.gradeOfName[code] = int32(grade)
					}
				}
			}
		case "special_cost":
			for i, key := range sec.Keys {
				tpl, cost := atoi(key), atoi(sec.Values[i])
				if tpl > 0 {
					t.specialCost[int32(tpl)] = int32(cost)
				}
			}
		case "normal_cost":
			for i, key := range sec.Keys {
				grade, cost := atoi(key), atoi(sec.Values[i])
				t.normalCost[int32(grade)] = int32(cost)
				if int32(cost) > t.normalCostMax {
					t.normalCostMax = int32(cost)
				}
			}
		}
	}
	if len(t.taoluNumByName) == 0 || t.store == nil {
		return
	}
	byNum := map[int32][]int32{}
	for _, row := range t.store.Rows {
		num, ok := t.taoluNumByName[row.Taolu]
		if !ok {
			continue
		}
		byNum[num] = append(byNum[num], row.Index)
		if name, ok := t.taoluNameByNum[num]; ok {
			t.taoluNameByStore[row.Index] = name
		}
	}
	for num, stores := range byNum {
		sort.Slice(stores, func(i, j int) bool { return stores[i] < stores[j] })
		rows := make([]TaoluSkillDef, 0, len(stores))
		for _, no := range stores {
			rows = append(rows, TaoluSkillDef{StoreIndex: no, LimitListNo: t.limitByStore[no]})
		}
		t.taoluRowsByNum[num] = rows
	}
}

// loadAddTaolu tersureaddtaolu.ini。
func (t *Tables) loadAddTaolu() {
	secs := t.sections("tersureaddtaolu.ini")
	if secs == nil {
		return
	}
	out := &AddTaoluTable{CostID: map[int32]map[int32]int32{}, Slots: SecondTaoLuDefaultSlots, GupuNames: map[string]bool{}}
	for _, sec := range secs {
		switch strings.ToLower(strings.TrimSpace(sec.Name)) {
		case "base_info":
			for i, key := range sec.Keys {
				value := sec.Values[i]
				switch strings.ToLower(strings.TrimSpace(key)) {
				case "open_cost_num":
					out.OpenCost = parseTiers(value)
				case "set_cost_num":
					out.SetCost = parseTiers(value)
				case "second_taolu_counts":
					if n := atoi(value); n > 0 {
						out.Slots = int32(n)
					}
				case "grand_prop_list":
					out.GrandPropList = parsePropGroups(value)
				case "grand_prop_ex_list":
					out.GrandPropExList = parsePropGroups(value)
				}
			}
		case "special_cost_list":
			for i := range sec.Keys {
				if name := strings.ToLower(strings.TrimSpace(sec.Values[i])); name != "" {
					out.GupuNames[name] = true
				}
			}
		case "cost_id":
			for i, key := range sec.Keys {
				id := atoi(key)
				if id <= 0 {
					continue
				}
				per := out.CostID[int32(id)]
				if per == nil {
					per = map[int32]int32{}
					out.CostID[int32(id)] = per
				}
				// 值 "1,10;2,3;3,2;4,5" = 槽号,数量
				for _, part := range strings.Split(sec.Values[i], ";") {
					nums := strings.SplitN(strings.TrimSpace(part), ",", 2)
					if len(nums) != 2 {
						continue
					}
					per[int32(atoi(nums[0]))] = int32(atoi(nums[1]))
				}
			}
		}
	}
	t.addTaolu = out
}

// loadUpgrade sdupgradetersure.ini：[ILV] 当前等级 → 一档规则（键大小写与
// ReqLevel/RdqLevel 两种拼写都认）。
func (t *Tables) loadUpgrade() {
	for _, sec := range t.sections("sdupgradetersure.ini") {
		level := atoi(sec.Name)
		rule := UpgradeRule{}
		for i, key := range sec.Keys {
			value := atoi(sec.Values[i])
			switch strings.ToUpper(strings.TrimSpace(key)) {
			case "ILV":
				if value > 0 {
					level = value
				}
			case "REQLEVEL", "RDQLEVEL":
				rule.ReqLevel = int32(value)
			case "QLV":
				rule.QLV = int32(value)
			case "STEP":
				rule.Step = int32(value)
			case "STUFFNUM":
				rule.StuffNum = int32(value)
			}
		}
		if level > 0 && rule.QLV > 0 {
			t.upgrade[int32(level)] = rule
		}
	}
}

// loadRefreshPools skillrefreshstorehhtmp.ini（门派 0）/ skillrefreshstorehhtjh.ini
// （江湖 1）：[Other] r=模板号；[Special] r=lo,hi,模板号。
func (t *Tables) loadRefreshPools() {
	for skillType, name := range map[int32]string{SkillTypeSchool: "skillrefreshstorehhtmp.ini", SkillTypeJiangHu: "skillrefreshstorehhtjh.ini"} {
		secs := t.sections(name)
		if secs == nil {
			continue
		}
		pool := &RefreshPool{}
		for _, sec := range secs {
			for i := range sec.Keys {
				value := strings.TrimSpace(sec.Values[i])
				switch strings.ToLower(strings.TrimSpace(sec.Name)) {
				case "other":
					if n := atoi(value); n > 0 {
						pool.Other = append(pool.Other, int32(n))
					}
				case "special":
					parts := strings.SplitN(value, ",", 3)
					if len(parts) != 3 {
						continue
					}
					lo, hi, tpl := atoi(parts[0]), atoi(parts[1]), atoi(parts[2])
					if tpl > 0 {
						pool.Special = append(pool.Special, [3]int32{int32(lo), int32(hi), int32(tpl)})
					}
				}
			}
		}
		if len(pool.Other) > 0 || len(pool.Special) > 0 {
			t.refreshPools[skillType] = pool
		}
	}
}

// indexCombatPacks 按 propstore PropName 扫 proppack：单行常量直加、无条件、
// 无表达式的包 → 族 → 显示值 → 包 id。
func (t *Tables) indexCombatPacks(packs *modifypack.Set) {
	if packs == nil {
		return
	}
	byProp := map[string]map[int32]string{}
	packs.Each(modifypack.Prop, func(pack *modifypack.Pack) bool {
		if len(pack.Rows) != 1 {
			return true
		}
		row := pack.Rows[0]
		if row.Mode != modifypack.ModeAdd || row.Cond != "" || row.Expr != nil || row.Raw != "" || row.Value != float64(int32(row.Value)) {
			return true
		}
		if byProp[row.Prop] == nil {
			byProp[row.Prop] = map[int32]string{}
		}
		// 同值多包：保留 id 数值最小的（区段起点，与参考服 start 口径一致）。
		if old, ok := byProp[row.Prop][int32(row.Value)]; !ok || atoi(pack.ID) < atoi(old) {
			byProp[row.Prop][int32(row.Value)] = pack.ID
		}
		return true
	})
	for _, f := range families {
		name := t.propNames[f.propID]
		if name == "" {
			name = f.propName
		}
		for value, id := range byProp[name] {
			if value < f.dispMin || value > f.dispMax {
				continue
			}
			if t.familyPack[f.propID] == nil {
				t.familyPack[f.propID] = map[int32]string{}
			}
			t.familyPack[f.propID][value] = id
		}
		values := make([]int32, 0, len(t.familyPack[f.propID]))
		for value := range t.familyPack[f.propID] {
			values = append(values, value)
		}
		if len(values) == 0 {
			continue // 该族没有可用的战斗包：只有显示
		}
		sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
		t.familyValue[f.propID] = values
	}
}

// parseTiers 解析 "low,high,value;low,high,value"。
func parseTiers(value string) []Tier {
	out := make([]Tier, 0, 4)
	for _, part := range strings.Split(value, ";") {
		nums := strings.SplitN(strings.TrimSpace(part), ",", 3)
		if len(nums) != 3 {
			continue
		}
		out = append(out, Tier{int32(atoi(nums[0])), int32(atoi(nums[1])), int32(atoi(nums[2]))})
	}
	return out
}

// tierValue v 落在哪个档（下界开、上界闭）；没有 0。
func tierValue(tiers []Tier, v int32) int32 {
	for _, tier := range tiers {
		if v > tier.Low && v <= tier.High {
			return tier.Value
		}
	}
	return 0
}

// parsePropGroups 解析 "14,15,12;17,18,12"（分号分组）。
func parsePropGroups(value string) [][]int32 {
	groups := make([][]int32, 0, 2)
	for _, group := range strings.Split(value, ";") {
		group = strings.TrimSpace(group)
		if group == "" {
			continue
		}
		ids := make([]int32, 0, 4)
		for _, item := range strings.Split(group, ",") {
			ids = append(ids, int32(atoi(item)))
		}
		if len(ids) > 0 {
			groups = append(groups, ids)
		}
	}
	return groups
}
